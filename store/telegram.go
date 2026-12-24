package store

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"nofx/crypto"
)

type TelegramConfig struct {
	UserID         string                 `gorm:"primaryKey"`
	BotToken       crypto.EncryptedString `gorm:"column:bot_token"`
	ChatID         string
	Enabled        bool
	NotifyOpened   bool
	NotifyClosed   bool
	NotifyRejected bool `gorm:"default:true"`
	EnabledAt      int64
	CursorMS       int64
}
type TelegramFill struct {
	UserID                                                 string `gorm:"primaryKey"`
	TraderID                                               string `gorm:"primaryKey"`
	ExecID                                                 string `gorm:"primaryKey"`
	Symbol, Side, LinkID, Qty, ClosedQty, Price, ClosedPnL string
	OrderID, CloseType                                     string
	TimeMS                                                 int64
}

// Context is recorded at submission so later model changes cannot rewrite history.
type TelegramOrderContext struct {
	UserID                        string `gorm:"primaryKey"`
	TraderID                      string `gorm:"primaryKey"`
	OrderID                       string `gorm:"primaryKey"`
	Symbol, Action, Model, Reason string
	Leverage                      int
	Stop, Target                  float64
}

func (s *Store) SaveTelegramOrderContext(c TelegramOrderContext) error {
	return s.gdb.Clauses(clause.OnConflict{DoNothing: true}).Create(&c).Error
}

type TelegramEvent struct {
	UserID   string `gorm:"primaryKey"`
	TraderID string `gorm:"primaryKey"`
	ExecID   string `gorm:"primaryKey"`
	Message  string
	Sent     bool
}

func (s *Store) TelegramConfig(user string) (TelegramConfig, error) {
	c := TelegramConfig{UserID: user, NotifyOpened: true, NotifyClosed: true, NotifyRejected: true}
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
func (s *Store) ApplyTelegramFills(user, trader, tag string, fills []TelegramFill, cursor int64, configuredModel ...string) error {
	return s.gdb.Transaction(func(tx *gorm.DB) error {
		for i := range fills {
			fills[i].UserID = user
			fills[i].TraderID = trader
			if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "user_id"}, {Name: "trader_id"}, {Name: "exec_id"}}, DoUpdates: clause.AssignmentColumns([]string{"order_id", "close_type", "closed_pn_l"})}).Create(&fills[i]).Error; err != nil {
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
		var contexts []TelegramOrderContext
		if err := tx.Where("user_id = ? AND trader_id = ?", user, trader).Find(&contexts).Error; err != nil {
			return err
		}
		byOrder := map[string]TelegramOrderContext{}
		for _, c := range contexts {
			byOrder[c.OrderID] = c
		}
		// Older fills predate order context storage. Match their decision log
		// by symbol, direction and nearby execution time.
		var history []DecisionRecordDB
		if err := tx.Select("timestamp", "execution_log", "decisions").Where("trader_id = ?", trader).Order("timestamp DESC").Limit(500).Find(&history).Error; err != nil {
			return err
		}
		fallback := func(f TelegramFill) TelegramOrderContext {
			for _, r := range history {
				delta := r.Timestamp.UnixMilli() - f.TimeMS
				if delta < -120000 || delta > 120000 {
					continue
				}
				var actions []DecisionAction
				var logs []string
				if json.Unmarshal([]byte(r.Decisions), &actions) != nil || json.Unmarshal([]byte(r.ExecutionLog), &logs) != nil {
					continue
				}
				submitted := false
				for _, l := range logs {
					if strings.HasPrefix(l, f.Symbol+" submitted ") && (f.OrderID == "" || strings.HasSuffix(l, " "+f.OrderID)) {
						submitted = true
						break
					}
				}
				if !submitted {
					continue
				}
				for _, a := range actions {
					if a.Symbol == f.Symbol && a.Success && (a.Action == "open_long" || a.Action == "open_short" || a.Action == "close_long" || a.Action == "close_short") {
						model := ""
						if len(configuredModel) > 0 {
							model = configuredModel[0]
						}
						return TelegramOrderContext{Action: a.Action, Reason: a.Reasoning, Leverage: a.Leverage, Model: model}
					}
				}
			}
			return TelegramOrderContext{}
		}
		type position struct {
			qty, entry, leverage float64
			side                 string
			owned                bool
		}
		positions := map[string]position{}
		for _, f := range ledger {
			qty, _ := strconv.ParseFloat(f.Qty, 64)
			closed, _ := strconv.ParseFloat(f.ClosedQty, 64)
			price, _ := strconv.ParseFloat(f.Price, 64)
			if qty <= 0 || math.IsNaN(qty) || math.IsInf(qty, 0) {
				continue
			}
			p := positions[f.Symbol]
			kind := ""
			ctx, found := byOrder[f.OrderID]
			if !found && strings.HasPrefix(f.LinkID, tag) {
				ctx = fallback(f)
			}
			margin := 0.0
			if closed > 0 {
				if p.owned && p.qty > 0 && p.side != f.Side {
					kind = "CLOSED"
					if p.leverage > 0 {
						margin = closed * p.entry / p.leverage
					}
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
				if p.qty == 0 {
					p.entry = price
					p.leverage = float64(ctx.Leverage)
				} else {
					p.entry = (p.entry*p.qty + price*qty) / (p.qty + qty)
					if p.leverage != float64(ctx.Leverage) {
						p.leverage = 0
					}
				}
				p.qty += qty
				if p.owned {
					kind = "OPENED"
					if ctx.Leverage > 0 {
						margin = qty * price / float64(ctx.Leverage)
					}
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
			amount := "unavailable"
			if margin > 0 {
				amount = fmt.Sprintf("%.2f USDT", margin)
			}
			msg := fmt.Sprintf("%s %s %s\nMargin: %s", f.Symbol, side, kind, amount)
			if kind == "OPENED" {
				msg += "\n" + telegramProtection("TP", ctx.Target, price, f.Side)
				msg += "\n" + telegramProtection("SL", ctx.Stop, price, f.Side)
				reason := shortTelegramReason(ctx.Reason)
				if reason == "" {
					reason = "Unavailable"
				}
				model := ctx.Model
				if model == "" && len(configuredModel) > 0 {
					model = configuredModel[0]
				}
				if model == "" {
					model = "Unknown"
				}
				msg += fmt.Sprintf("\nReason: %q\nModel: %s", reason, model)
			} else {
				reason := "Close reason unavailable"
				switch strings.ToLower(f.CloseType) {
				case "stoploss", "partialstoploss", "createbystoploss":
					reason = "Reached SL"
				case "takeprofit", "partialtakeprofit", "createbytakeprofit":
					reason = "Reached TP"
				case "trailingstop", "createbytrailingstop":
					reason = "Trailing stop"
				default:
					if strings.HasPrefix(ctx.Action, "close_") {
						reason = "AI exit"
						if r := shortTelegramReason(ctx.Reason); r != "" {
							reason += ": " + r
						}
					}
				}
				if pnl, e := strconv.ParseFloat(f.ClosedPnL, 64); e == nil {
					if reason == "Reached TP" || reason == "Reached SL" {
						if pnl > 0 {
							reason += " (win)"
						} else if pnl < 0 {
							reason += " (loss)"
						}
					}
				}
				msg += "\nReason: " + reason
				if f.ClosedPnL != "" {
					msg += "\nRealized P&L: " + f.ClosedPnL + " USDT"
				}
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
func (s *Store) UpdateTelegram(user, token, chat string, enabled, opened, closed bool, rejected ...bool) error {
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
	if len(rejected) > 0 {
		c.NotifyRejected = rejected[0]
	}
	return s.gdb.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&c).Error; err != nil {
			return err
		}
		// GORM applies default:true on inserts; preserve an explicit false.
		if err := tx.Model(&TelegramConfig{}).Where("user_id = ?", user).Update("notify_rejected", c.NotifyRejected).Error; err != nil {
			return err
		}
		if !c.NotifyRejected {
			if err := tx.Where("user_id = ? AND sent = ? AND exec_id LIKE ?", user, false, "failure-%").Delete(&TelegramEvent{}).Error; err != nil {
				return err
			}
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

// Percentages describe the directional price move from the execution price.
func telegramProtection(label string, level, entry float64, side string) string {
	if level <= 0 || entry <= 0 || math.IsNaN(level) || math.IsInf(level, 0) || math.IsNaN(entry) || math.IsInf(entry, 0) || (side != "Buy" && side != "Sell") {
		return label + " - unavailable"
	}
	change := (level - entry) / entry * 100
	if side == "Sell" {
		change = -change
	}
	return fmt.Sprintf("%s - %s (%+.2f%%)", label, strconv.FormatFloat(level, 'f', -1, 64), change)
}

func shortTelegramReason(s string) string {
	// Legacy decision reasons include a timeframe and notional prefix.
	if parts := strings.Split(s, " · "); len(parts) == 3 && strings.HasSuffix(parts[1], " USDT") {
		s = parts[2]
	}
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > 240 {
		s = string(r[:237]) + "..."
	}
	return s
}

// Queue a failure alert independently of execution history. No HOLD decisions
// reach this path. The monitor delivers it through the existing outbox.
func (s *Store) QueueTelegramFailure(user, trader, symbol, action, reason, model string) error {
	cfg, err := s.TelegramConfig(user)
	if err != nil {
		return err
	}
	if !cfg.Enabled || !cfg.NotifyRejected {
		return nil
	}
	msg := fmt.Sprintf("%s %s\nReason: %s\nModel: %s", symbol, strings.ToUpper(action), reason, model)
	e := TelegramEvent{UserID: user, TraderID: trader, ExecID: "failure-" + uuid.NewString(), Message: msg}
	return s.gdb.Create(&e).Error
}
