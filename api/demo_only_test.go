package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"nofx/store"
	"nofx/trader/bybit"
)

func TestDemoOnlyAccounts(t *testing.T) {
	s := new(Server)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	s.handleGetSupportedExchanges(c)
	var venues []SafeExchangeConfig
	if err := json.Unmarshal(w.Body.Bytes(), &venues); err != nil || len(venues) != 1 || venues[0].ExchangeType != "bybit" || venues[0].Testnet {
		t.Fatalf("unexpected exchange list: %s", w.Body)
	}
	for _, ex := range []*store.Exchange{{ExchangeType: "binance"}, {ExchangeType: "bybit", Testnet: true}, {ExchangeType: "hyperliquid"}} {
		if client, err := buildExchangeProbeTrader(ex, "user"); client != nil || err == nil {
			t.Fatal("legacy or testnet client allowed")
		}
	}
	client, err := buildExchangeProbeTrader(&store.Exchange{ExchangeType: "bybit"}, "user")
	if _, ok := client.(*bybit.BybitTrader); !ok || err != nil {
		t.Fatalf("demo client missing: %v", err)
	}
	if broker, _, err := s.planningBroker(context.Background(), "user", "legacy"); err == nil || broker != nil {
		t.Fatal("Frontier broker enabled")
	}
	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	s.handlePlanningAccountClose(c)
	if w.Code != 400 {
		t.Fatal("Frontier close enabled")
	}
}
