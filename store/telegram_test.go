package store

import (
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"strings"
	"testing"
	"time"
)

func telegramTestStore(t *testing.T) *Store {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/test.db"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&TelegramConfig{}, &TelegramFill{}, &TelegramEvent{}, &TelegramOrderContext{}, &DecisionRecordDB{}); err != nil {
		t.Fatal(err)
	}
	s, err := NewFromGorm(db)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func TestTelegramFillsOwnershipAndDeduplication(t *testing.T) {
	t.Setenv("NOFX_TELEGRAM_BOT_TOKEN", "")
	t.Setenv("VITE_TELEGRAM_BOT_TOKEN", "")
	t.Setenv("NOFX_TELEGRAM_CHAT_ID", "")
	t.Setenv("VITE_TELEGRAM_CHAT_ID", "")
	s := telegramTestStore(t)
	if err := s.UpdateTelegram("u", "123:abc", "456", true); err != nil {
		t.Fatal(err)
	}
	cfg, _ := s.TelegramConfig("u")
	now := time.Now().UnixMilli() + 100
	fills := []TelegramFill{
		{ExecID: "foreign", Symbol: "SOLUSDT", Side: "Buy", LinkID: "other", Qty: "2", ClosedQty: "0", Price: "10", TimeMS: now},
		{ExecID: "a", Symbol: "ETHUSDT", Side: "Buy", LinkID: "sniper-tag", Qty: "1", ClosedQty: "0", Price: "100", TimeMS: now + 1},
		{ExecID: "b", Symbol: "ETHUSDT", Side: "Sell", Qty: "1", ClosedQty: "1", Price: "110", ClosedPnL: "10", TimeMS: now + 2},
		{ExecID: "c", Symbol: "SOLUSDT", Side: "Sell", Qty: "2", ClosedQty: "2", Price: "11", TimeMS: now + 3},
	}
	for i := 0; i < 2; i++ {
		if err := s.ApplyTelegramFills("u", "tr", "sniper-", fills, now+4); err != nil {
			t.Fatal(err)
		}
	}
	events, err := s.PendingTelegram("u", "tr")
	if err != nil || len(events) != 2 {
		t.Fatalf("events=%v err=%v", events, err)
	}
	if cfg.EnabledAt > now {
		t.Fatal("bad activation time")
	}
	for _, e := range events {
		if err = s.MarkTelegramSent(e); err != nil {
			t.Fatal(err)
		}
	}
	if err = s.ApplyTelegramFills("u", "tr", "sniper-", fills, now+5); err != nil {
		t.Fatal(err)
	}
	events, _ = s.PendingTelegram("u", "tr")
	if len(events) != 0 {
		t.Fatal("duplicate notifications")
	}
}
func TestTelegramDisabledAndExternalMix(t *testing.T) {
	t.Setenv("NOFX_TELEGRAM_BOT_TOKEN", "")
	t.Setenv("VITE_TELEGRAM_BOT_TOKEN", "")
	t.Setenv("NOFX_TELEGRAM_CHAT_ID", "")
	t.Setenv("VITE_TELEGRAM_CHAT_ID", "")
	s := telegramTestStore(t)
	if err := s.UpdateTelegram("u", "123:abc", "456", true); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UnixMilli() + 100
	fills := []TelegramFill{
		{ExecID: "a", Symbol: "X", Side: "Buy", LinkID: "sn-tag", Qty: "1", ClosedQty: "0", TimeMS: now},
		{ExecID: "b", Symbol: "X", Side: "Buy", LinkID: "foreign", Qty: "1", ClosedQty: "0", TimeMS: now + 1},
		{ExecID: "c", Symbol: "X", Side: "Sell", Qty: "2", ClosedQty: "2", TimeMS: now + 2},
	}
	if err := s.ApplyTelegramFills("u", "tr", "sn-", fills, now+3); err != nil {
		t.Fatal(err)
	}
	e, _ := s.PendingTelegram("u", "tr")
	if len(e) != 1 {
		t.Fatalf("expected only initial open, got %v", e)
	}
	if err := s.UpdateTelegram("u", "", "456", false); err != nil {
		t.Fatal(err)
	}
	e, _ = s.PendingTelegram("u", "tr")
	if len(e) != 0 {
		t.Fatal("pending events retained after disabling")
	}
}

func TestTelegramMessageDetails(t *testing.T) {
	t.Setenv("NOFX_TELEGRAM_BOT_TOKEN", "")
	t.Setenv("VITE_TELEGRAM_BOT_TOKEN", "")
	t.Setenv("NOFX_TELEGRAM_CHAT_ID", "")
	t.Setenv("VITE_TELEGRAM_CHAT_ID", "")
	s := telegramTestStore(t)
	if err := s.UpdateTelegram("u", "123:abc", "456", true); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UnixMilli() + 100
	if err := s.SaveTelegramOrderContext(TelegramOrderContext{UserID: "u", TraderID: "tr", OrderID: "open", Symbol: "ETHUSDT", Action: "open_long", Model: "gemini-3.5-flash-lite", Reason: "Momentum breakout", Leverage: 5, Stop: 1555, Target: 1610}); err != nil {
		t.Fatal(err)
	}
	fills := []TelegramFill{
		{ExecID: "a", OrderID: "open", Symbol: "ETHUSDT", Side: "Buy", LinkID: "sn-tag", Qty: "0.25", ClosedQty: "0", Price: "1570.14", TimeMS: now},
		{ExecID: "b", OrderID: "tp", Symbol: "ETHUSDT", Side: "Sell", Qty: "0.25", ClosedQty: "0.25", Price: "1595.50", ClosedPnL: "6.34", CloseType: "TakeProfit", TimeMS: now + 1},
	}
	if err := s.ApplyTelegramFills("u", "tr", "sn-", fills, now+2); err != nil {
		t.Fatal(err)
	}
	events, err := s.PendingTelegram("u", "tr")
	if err != nil || len(events) != 2 {
		t.Fatal(events, err)
	}
	if events[0].Message != "ETHUSDT long OPENED\nMargin: 78.51 USDT\nTP: 1610 (+2.54%)\nSL: 1555 (-0.96%)\nReason: Momentum breakout\nModel: gemini-3.5-flash-lite" {
		t.Fatal(events[0].Message)
	}
	if events[1].Message != "ETHUSDT long CLOSED\nMargin: 78.51 USDT\nReason: Reached TP (win)\nRealized P&L: 6.34 USDT" {
		t.Fatal(events[1].Message)
	}
	fills[1].ExecID = "c"
	fills[1].CloseType = "StopLoss"
	fills[1].ClosedPnL = "-3.00"
	fills = append(fills[:1], fills[1])
	fills[0].ExecID = "d"
	fills[0].OrderID = "open2"
	fills[0].TimeMS = now + 3
	fills[1].TimeMS = now + 4
	if err = s.SaveTelegramOrderContext(TelegramOrderContext{UserID: "u", TraderID: "tr", OrderID: "open2", Action: "open_long", Leverage: 5}); err != nil {
		t.Fatal(err)
	}
	if err = s.ApplyTelegramFills("u", "tr", "sn-", fills, now+5); err != nil {
		t.Fatal(err)
	}
	events, _ = s.PendingTelegram("u", "tr")
	found := false
	for _, e := range events {
		if e.ExecID == "c" && strings.Contains(e.Message, "Reached SL (loss)") {
			found = true
		}
	}
	if !found {
		t.Fatal("missing stop-loss reason", events)
	}
}

func TestTelegramAlwaysSendsFailuresWhenEnabled(t *testing.T) {
	t.Setenv("NOFX_TELEGRAM_BOT_TOKEN", "")
	t.Setenv("VITE_TELEGRAM_BOT_TOKEN", "")
	t.Setenv("NOFX_TELEGRAM_CHAT_ID", "")
	t.Setenv("VITE_TELEGRAM_CHAT_ID", "")
	s := telegramTestStore(t)
	if err := s.UpdateTelegram("u", "123:abc", "456", true); err != nil {
		t.Fatal(err)
	}
	if err := s.QueueTelegramFailure("u", "tr", "ETHUSDT", "ORDER BLOCKED", "Insufficient available margin", "gemini-3.5-flash-lite"); err != nil {
		t.Fatal(err)
	}
	events, _ := s.PendingTelegram("u", "tr")
	if len(events) != 1 || !strings.Contains(events[0].Message, "Insufficient available margin") {
		t.Fatal(events)
	}
	if err := s.UpdateTelegram("u", "", "456", true); err != nil {
		t.Fatal(err)
	}
	if err := s.gdb.Model(&TelegramConfig{}).Where("user_id = ?", "u").Updates(map[string]interface{}{
		"notify_opened": false, "notify_closed": false, "notify_rejected": false,
	}).Error; err != nil {
		t.Fatal(err)
	}
	cfg, _ := s.TelegramConfig("u")
	if !cfg.NotifyOpened || !cfg.NotifyClosed || !cfg.NotifyRejected {
		t.Fatal("legacy preferences must not disable notifications")
	}
	if err := s.QueueTelegramFailure("u", "tr", "ETHUSDT", "ORDER BLOCKED", "Insufficient available margin", "model"); err != nil {
		t.Fatal(err)
	}
	events, _ = s.PendingTelegram("u", "tr")
	if len(events) != 2 {
		t.Fatal("failure alert was not queued")
	}
}

func TestTelegramProtection(t *testing.T) {
	for _, tc := range []struct {
		label        string
		level, entry float64
		side, want   string
	}{
		{"TP", 97.75, 100, "Sell", "TP: 97.75 (+2.25%)"},
		{"SL", 101.5, 100, "Sell", "SL: 101.5 (-1.50%)"},
		{"TP", 0, 100, "Buy", "TP: unavailable"},
		{"SL", 98.5, 100, "Buy", "SL: 98.5 (-1.50%)"},
	} {
		if got := telegramProtection(tc.label, tc.level, tc.entry, tc.side); got != tc.want {
			t.Fatalf("got %q, want %q", got, tc.want)
		}
	}
}
