package store

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"nofx/crypto"
)

type TelegramConfig struct {
	UserID       string                 `gorm:"primaryKey"`
	BotToken     crypto.EncryptedString `gorm:"column:bot_token"`
	ChatID       string
	Enabled      bool
	NotifyOpened bool
	NotifyClosed bool
	EnabledAt    int64
	CursorMS     int64
}
type TelegramFill struct {
	UserID                                                 string `gorm:"primaryKey"`
	TraderID                                               string `gorm:"primaryKey"`
	ExecID                                                 string `gorm:"primaryKey"`
	Symbol, Side, LinkID, Qty, ClosedQty, Price, ClosedPnL string
	TimeMS                                                 int64
}
type TelegramEvent struct {
	UserID   string `gorm:"primaryKey"`
	TraderID string `gorm:"primaryKey"`
	ExecID   string `gorm:"primaryKey"`
	Message  string
	Sent     bool
}

func (s *Store) TelegramConfig(user string) (TelegramConfig, error) {
	c := TelegramConfig{UserID: user, NotifyOpened: true, NotifyClosed: true}
	var saved TelegramConfig
	e := s.gdb.Where("user_id = ?", user).First(&saved).Error
	if e == nil {
		c = saved
	} else if e != gorm.ErrRecordNotFound {
		return c, e
	}
	return c, nil
}
func TelegramEnv() (string, string) {
	token := strings.TrimSpace(os.Getenv("NOFX_TELEGRAM_BOT_TOKEN"))
	chat := strings.TrimSpace(os.Getenv("NOFX_TELEGRAM_CHAT_ID"))
	if token == "" {
		token = strings.TrimSpace(os.Getenv("VITE_TELEGRAM_BOT_TOKEN"))
	}
	if chat == "" {
		chat = strings.TrimSpace(os.Getenv("VITE_TELEGRAM_CHAT_ID"))
	}
	return token, chat
}
func (c TelegramConfig) Credentials() (string, string) {
	t, id := TelegramEnv()
	if t == "" {
		t = string(c.BotToken)
	}
	if id == "" {
		id = c.ChatID
	}
	return t, id
}
func (s *Store) SaveTelegram(c TelegramConfig) error {
	return s.gdb.Save(&c).Error
}

// Apply confirmed exchange executions and create a durable notification outbox.
// Replaying the ledger reconstructs ownership across restarts and partial fills.
func (s *Store) ApplyTelegramFills(user, trader, tag string, fills []TelegramFill, cursor int64) error {
	return s.gdb.Transaction(func(tx *gorm.DB) error {
		for i := range fills {
			fills[i].UserID = user
			fills[i].TraderID = trader
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&fills[i]).Error; err != nil {
				return err
			}
		}
		var cfg TelegramConfig
		if err := tx.Where("user_id = ?", user).First(&cfg).Error; err != nil {
			return err
		}
		if !cfg.Enabled {
			return nil
		}
		var ledger []TelegramFill
		if err := tx.Where("user_id = ? AND trader_id = ?", user, trader).Find(&ledger).Error; err != nil {
			return err
		}
		sort.Slice(ledger, func(i, j int) bool {
			if ledger[i].TimeMS == ledger[j].TimeMS {
				return ledger[i].ExecID < ledger[j].ExecID
			}
			return ledger[i].TimeMS < ledger[j].TimeMS
		})
		type position struct {
			qty   float64
			side  string
			owned bool
		}
		positions := map[string]position{}
		for _, f := range ledger {
			var qty, closed float64
			fmt.Sscan(f.Qty, &qty)
			fmt.Sscan(f.ClosedQty, &closed)
			if qty <= 0 {
				continue
			}
			p := positions[f.Symbol]
			kind := ""
			if closed > 0 {
				if p.owned && p.qty > 0 && p.side != f.Side {
					kind = "CLOSED"
				}
				p.qty -= closed
				if p.qty < 1e-10 {
					p = position{}
				}
			} else {
				if p.qty == 0 {
					p = position{side: f.Side, owned: strings.HasPrefix(f.LinkID, tag)}
				}
				if p.side != f.Side || !strings.HasPrefix(f.LinkID, tag) {
					p.owned = false
				}
				p.qty += qty
				if p.owned {
					kind = "OPENED"
				}
			}
			positions[f.Symbol] = p
			if f.TimeMS < cfg.EnabledAt || kind == "" || kind == "OPENED" && !cfg.NotifyOpened || kind == "CLOSED" && !cfg.NotifyClosed {
				continue
			}
			side := "long"
			if f.Side == "Sell" {
				side = "short"
			}
			if kind == "CLOSED" {
				if side == "long" {
					side = "short"
				} else {
					side = "long"
				}
			}
			msg := fmt.Sprintf("%s %s %s\nQuantity: %s\nFill price: %s", f.Symbol, side, kind, f.Qty, f.Price)
			if kind == "CLOSED" && f.ClosedPnL != "" {
				msg += "\nRealized P&L: " + f.ClosedPnL + " USDT"
			}
			event := TelegramEvent{UserID: user, TraderID: trader, ExecID: f.ExecID, Message: msg}
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&event).Error; err != nil {
				return err
			}
		}
		return tx.Model(&TelegramConfig{}).Where("user_id = ? AND cursor_ms < ?", user, cursor).Update("cursor_ms", cursor).Error
	})
}
func (s *Store) PendingTelegram(user, trader string) ([]TelegramEvent, error) {
	var events []TelegramEvent
	err := s.gdb.Where("user_id = ? AND trader_id = ? AND sent = ?", user, trader, false).Order("exec_id").Limit(100).Find(&events).Error
	return events, err
}
func (s *Store) MarkTelegramSent(e TelegramEvent) error {
	return s.gdb.Model(&TelegramEvent{}).Where("user_id = ? AND trader_id = ? AND exec_id = ?", e.UserID, e.TraderID, e.ExecID).Update("sent", true).Error
}
func (s *Store) UpdateTelegram(user, token, chat string, enabled, opened, closed bool) error {
	c, err := s.TelegramConfig(user)
	if err != nil {
		return err
	}
	envToken, envChat := TelegramEnv()
	if token != "" && envToken == "" {
		c.BotToken = crypto.EncryptedString(token)
	}
	if envChat == "" {
		c.ChatID = chat
	}
	if enabled {
		t, id := c.Credentials()
		if t == "" || id == "" {
			return fmt.Errorf("bot token and chat ID are required")
		}
	}
	if enabled && !c.Enabled {
		c.EnabledAt = time.Now().UnixMilli()
		c.CursorMS = 0
	}
	c.Enabled = enabled
	c.NotifyOpened = opened
	c.NotifyClosed = closed
	return s.gdb.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&c).Error; err != nil {
			return err
		}
		if !enabled {
			return tx.Where("user_id = ? AND sent = ?", user, false).Delete(&TelegramEvent{}).Error
		}
		return nil
	})
}

func (s *Store) EnabledTelegram() ([]TelegramConfig, error) {
	var configs []TelegramConfig
	err := s.gdb.Where("enabled = ?", true).Find(&configs).Error
	return configs, err
}
