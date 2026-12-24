package api

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"nofx/config"
	"nofx/crypto"
	"nofx/logger"
	"nofx/mcp/provider"
	"nofx/notify/telegram"
	"nofx/store"
	"nofx/trader/bybit"
	"strconv"

	"github.com/gin-gonic/gin"
)

type telegramRequest struct {
	BotToken       string `json:"botToken"`
	ChatID         string `json:"chatId"`
	Enabled        bool   `json:"enabled"`
	NotifyOpened   bool   `json:"notifyOpened"`
	NotifyClosed   bool   `json:"notifyClosed"`
	NotifyRejected *bool  `json:"notifyRejected"`
}

func (s *Server) telegramRoutes(r *gin.RouterGroup) {
	r.GET("/telegram-notifications", s.getTelegram)
	r.PUT("/telegram-notifications", s.putTelegram)
	r.POST("/telegram-notifications/test", s.testTelegram)
}
func (s *Server) getTelegram(c *gin.Context) {
	cfg, err := s.store.TelegramConfig(c.GetString("user_id"))
	if err != nil {
		c.JSON(500, gin.H{"error": "Cannot load Telegram settings"})
		return
	}
	token, chat := cfg.Credentials()
	et, ec := store.TelegramEnv()
	c.JSON(200, gin.H{"hasBotToken": token != "", "chatId": chat, "enabled": cfg.Enabled, "notifyOpened": cfg.NotifyOpened, "notifyClosed": cfg.NotifyClosed, "notifyRejected": cfg.NotifyRejected, "tokenFromEnv": et != "", "chatFromEnv": ec != ""})
}
func (s *Server) putTelegram(c *gin.Context) {
	var req telegramRequest
	if config.Get().TransportEncryption {
		var encrypted crypto.EncryptedPayload
		if c.ShouldBindJSON(&encrypted) != nil || encrypted.WrappedKey == "" || s.cryptoHandler == nil || s.cryptoHandler.cryptoService == nil {
			c.JSON(400, gin.H{"error": "Encrypted request required"})
			return
		}
		plain, err := s.cryptoHandler.cryptoService.DecryptSensitiveData(&encrypted)
		if err != nil || json.Unmarshal([]byte(plain), &req) != nil {
			c.JSON(400, gin.H{"error": "Invalid encrypted request"})
			return
		}
	} else if c.ShouldBindJSON(&req) != nil {
		c.JSON(400, gin.H{"error": "Invalid request"})
		return
	}
	req.BotToken = strings.TrimSpace(req.BotToken)
	req.ChatID = strings.TrimSpace(req.ChatID)
	current, err := s.store.TelegramConfig(c.GetString("user_id"))
	if err != nil {
		c.JSON(500, gin.H{"error": "Cannot load settings"})
		return
	}
	token, chat := current.Credentials()
	et, ec := store.TelegramEnv()
	if req.BotToken != "" && et == "" {
		token = req.BotToken
	}
	if ec == "" {
		chat = req.ChatID
	}
	if (token != "" || chat != "" || req.Enabled) && !telegram.Valid(token, chat) {
		c.JSON(400, gin.H{"error": "Enter a valid bot token and chat ID"})
		return
	}
	rejected := current.NotifyRejected
	if req.NotifyRejected != nil {
		rejected = *req.NotifyRejected
	}
	if err = s.store.UpdateTelegram(c.GetString("user_id"), req.BotToken, req.ChatID, req.Enabled, req.NotifyOpened, req.NotifyClosed, rejected); err != nil {
		c.JSON(400, gin.H{"error": "Cannot save Telegram settings"})
		return
	}
	s.getTelegram(c)
}
func (s *Server) testTelegram(c *gin.Context) {
	cfg, err := s.store.TelegramConfig(c.GetString("user_id"))
	if err != nil {
		c.JSON(500, gin.H{"error": "Cannot load settings"})
		return
	}
	token, chat := cfg.Credentials()
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()
	if err = telegram.Send(ctx, token, chat, "Telegram connection test."); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

// The monitor remains active while the backend runs, including when Autopilot
// is stopped. It reads executions only and never submits orders.
func (s *Server) startTelegramMonitor() {
	if s.store == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.telegramCancel = cancel
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			s.pollTelegram(ctx)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}
func (s *Server) pollTelegram(ctx context.Context) {
	configs, err := s.store.EnabledTelegram()
	if err != nil {
		return
	}
configLoop:
	for _, cfg := range configs {
		if ctx.Err() != nil {
			return
		}
		id := store.SniperID(cfg.UserID)
		s.deliverTelegram(ctx, cfg.UserID, id)
		bot, err := s.store.Trader().GetByID(id)
		if err != nil || bot.UserID != cfg.UserID {
			continue
		}
		ex, err := s.store.Exchange().GetByID(cfg.UserID, bot.ExchangeID)
		if err != nil || !ex.Enabled || ex.ExchangeType != "bybit" || ex.Testnet || ex.APIKey == "" || ex.SecretKey == "" {
			continue
		}
		b := bybit.NewBybitTrader(string(ex.APIKey), string(ex.SecretKey))
		now := time.Now().UTC()
		start := now.Add(-7*24*time.Hour + time.Minute)
		if cfg.CursorMS > 0 {
			candidate := time.UnixMilli(cfg.CursorMS).Add(-2 * time.Minute)
			if candidate.After(start) && candidate.Before(now) {
				start = candidate
			}
		}
		query, cancel := context.WithTimeout(ctx, 25*time.Second)
		fills, err := b.TelegramFills(query, start, now)
		cancel()
		if err != nil {
			logger.Warnf("Telegram execution sync failed for Sniper")
			continue
		}
		// Resolve exchange-triggered exits from order history. A failed lookup
		// remains unknown and is retried on the overlapping next poll.
		for i := range fills {
			f := &fills[i]
			closed, _ := strconv.ParseFloat(f.ClosedQty, 64)
			if closed > 0 && f.TimeMS >= cfg.EnabledAt && f.OrderID != "" && f.ClosedPnL == "" {
				lookup, done := context.WithTimeout(ctx, 8*time.Second)
				pnl, e := b.TelegramClosedPnL(lookup, f.Symbol, f.OrderID, time.UnixMilli(f.TimeMS))
				done()
				if e == nil {
					f.ClosedPnL = pnl
				} else if time.Since(time.UnixMilli(f.TimeMS)) < 2*time.Minute {
					// Bybit may publish closed P&L shortly after the execution.
					continue configLoop
				}
			}
			if closed > 0 && f.TimeMS >= cfg.EnabledAt && f.OrderID != "" && !knownTelegramCloseType(f.CloseType) {
				lookup, done := context.WithTimeout(ctx, 8*time.Second)
				kind, e := b.TelegramCloseType(lookup, f.Symbol, f.OrderID)
				done()
				if e != nil {
					logger.Warnf("Telegram close reason lookup failed; will retry")
					continue configLoop
				}
				f.CloseType = kind
			}
		}
		model := ""
		if ai, e := s.store.AIModel().Get(cfg.UserID, bot.AIModelID); e == nil {
			model = ai.CustomModelName
			if model == "" && ai.Provider == "gemini" {
				model = provider.DefaultGeminiModel
			}
		}
		if err = s.store.ApplyTelegramFills(cfg.UserID, id, bybit.SniperOrderTag(id), fills, now.UnixMilli(), model); err != nil {
			logger.Warnf("Telegram execution storage failed")
			continue
		}
		s.deliverTelegram(ctx, cfg.UserID, id)
	}
}

func (s *Server) deliverTelegram(ctx context.Context, user, id string) {
	events, err := s.store.PendingTelegram(user, id)
	if err != nil {
		return
	}
	for _, event := range events {
		current, err := s.store.TelegramConfig(user)
		if err != nil || !current.Enabled {
			break
		}
		if strings.HasPrefix(event.ExecID, "failure-") && !current.NotifyRejected {
			continue
		}
		token, chat := current.Credentials()
		sendCtx, stop := context.WithTimeout(ctx, 15*time.Second)
		err = telegram.Send(sendCtx, token, chat, event.Message)
		stop()
		if err != nil {
			logger.Warnf("Telegram delivery failed; will retry")
			break
		}
		if err = s.store.MarkTelegramSent(event); err != nil {
			logger.Warnf("Telegram delivery acknowledgement failed")
			break
		}
	}
}

func knownTelegramCloseType(kind string) bool {
	switch kind {
	case "StopLoss", "PartialStopLoss", "TakeProfit", "PartialTakeProfit", "TrailingStop", "CreateByStopLoss", "CreateByTakeProfit", "CreateByTrailingStop", "CreateByUser":
		return true
	}
	return false
}
