package trader

import (
	"nofx/store"
	"testing"
)

func TestDemoOnlyAutopilot(t *testing.T) {
	for _, venue := range []string{"", "binance", "hyperliquid", "okx", "bitget", "gate", "aster", "lighter", "kucoin", "indodax", "unknown"} {
		if tr, err := NewAutoTrader(AutoTraderConfig{Exchange: venue}, nil, "demo"); tr != nil || err == nil || err.Error() != store.DemoOnlyMessage {
			t.Fatalf("expected %q blocked before initialization", venue)
		}
	}
	if !store.DemoAccountAllowed("bybit", false) || store.DemoAccountAllowed("bybit", true) {
		t.Fatal("Bybit Demo and testnet must remain distinct")
	}
}
