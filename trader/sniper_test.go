package trader

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"nofx/mcp"
	"nofx/store"
	"nofx/trader/bybit"
)

type sniperTestModel struct {
	mcp.AIClient
	reply func(string, string) (string, error)
}

func (m sniperTestModel) CallWithMessages(system, input string) (string, error) {
	return m.reply(system, input)
}

type sniperTestTransport func(*http.Request) (*http.Response, error)

func (f sniperTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSniperCycle(t *testing.T) {
	for _, test := range []struct {
		name                                 string
		intervals                            []string
		leverage                             int
		changeList, rejectLeverage, external bool
		wantOrder                            bool
	}{
		{name: "model selects frames and protected entry", intervals: []string{"5", "240"}, leverage: 20, wantOrder: true},
		{name: "leverage cap", intervals: []string{"5", "240"}, leverage: 21},
		{name: "watchlist changed during inference", intervals: []string{"5", "240"}, leverage: 20, changeList: true},
		{name: "Bybit refused leverage", intervals: []string{"5", "240"}, leverage: 20, rejectLeverage: true},
		{name: "foreign position", external: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			st, err := store.New(filepath.Join(t.TempDir(), "sniper.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			const user = "owner"
			id := store.SniperID(user)
			strategy := &store.Strategy{ID: id, UserID: user, Name: store.SniperName}
			cfg := store.GetDefaultStrategyConfig("en")
			cfg.CoinSource = store.CoinSourceConfig{SourceType: "static", StaticCoins: []string{"BTCUSDT"}}
			if err := strategy.SetConfig(&cfg); err != nil {
				t.Fatal(err)
			}
			if err := st.Strategy().Create(strategy); err != nil {
				t.Fatal(err)
			}

			if err := st.Trader().Create(&store.Trader{ID: id, UserID: user, StrategyID: id, Name: store.SniperName, SniperRiskPercent: 10, SniperMinRewardRisk: 1.5, SniperMaxRewardRisk: 2}); err != nil {
				t.Fatal(err)
			}

			var intervals []string
			var submitted map[string]any
			transport := sniperTestTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Scheme != "https" || r.URL.Host != "api-demo.bybit.com" {
					t.Fatalf("unexpected destination %s", r.URL)
				}
				if r.URL.Path == "/v5/market/time" {
					return fakeSniperResponse(r, fmt.Sprintf(`{"retCode":0,"time":%d}`, time.Now().UnixMilli())), nil
				}
				result := ""
				switch r.URL.Path {
				case "/v5/account/wallet-balance":
					result = `{"list":[{"totalEquity":"1000","totalWalletBalance":"1000","totalAvailableBalance":"900"}]}`
				case "/v5/position/list":
					result = `{"list":[{"symbol":"BTCUSDT","positionIdx":0,"size":"0"}]}`
					if test.external {
						result = `{"list":[{"symbol":"BTCUSDT","positionIdx":0,"size":"0.002","side":"Buy","seq":42}]}`
					}
				case "/v5/execution/list":
					result = `{"list":[{"symbol":"BTCUSDT","side":"Buy","seq":42,"execQty":"0.002","orderLinkId":"other-bot"}]}`
				case "/v5/order/realtime", "/v5/position/set-leverage":
					result = `{"list":[]}`
					if r.URL.Path == "/v5/position/set-leverage" && test.rejectLeverage {
						return fakeSniperResponse(r, `{"retCode":10001,"retMsg":"cannot set leverage"}`), nil
					}
				case "/v5/market/instruments-info":
					result = `{"list":[{"symbol":"BTCUSDT","status":"Trading","contractType":"LinearPerpetual","settleCoin":"USDT","quoteCoin":"USDT","lotSizeFilter":{"qtyStep":"0.001","minOrderQty":"0.001","minNotionalValue":"5","maxMktOrderQty":"10"},"priceFilter":{"tickSize":"0.1"},"leverageFilter":{"maxLeverage":"100"}}]}`
				case "/v5/market/tickers":
					result = `{"list":[{"symbol":"BTCUSDT","lastPrice":"50000"}]}`
				case "/v5/market/kline":
					intervals = append(intervals, r.URL.Query().Get("interval"))
					list := make([]string, 0, 31)
					for i := 31; i > 0; i-- {
						list = append(list, fmt.Sprintf(`["%d","50000","50001","49999","50000","10"]`, i))
					}
					result = `{"list":[` + strings.Join(list, ",") + `]}`
				case "/v5/order/create":
					if err := json.NewDecoder(r.Body).Decode(&submitted); err != nil {
						t.Fatal(err)
					}
					result = `{"orderId":"test-order"}`
				default:
					t.Fatalf("unexpected Bybit request %s", r.URL.Path)
				}
				return fakeSniperResponse(r, `{"retCode":0,"result":`+result+`}`), nil
			})
			prev := http.DefaultTransport
			http.DefaultTransport = transport
			exchange := bybit.NewBybitTrader("fake", "fake")
			http.DefaultTransport = prev

			calls := 0
			model := sniperTestModel{reply: func(prompt, input string) (string, error) {
				calls++
				if prompt == selectFrames {
					return `{"BTCUSDT":["5m","4h"]}`, nil
				}
				if !strings.Contains(input, `"5m":[[`) || !strings.Contains(input, `"4h":[[`) {
					t.Fatalf("missing requested candles")
				}
				if test.changeList {
					cfg.CoinSource.StaticCoins = []string{}
					if err := strategy.SetConfig(&cfg); err != nil {
						t.Fatal(err)
					}
					if err := st.Strategy().Update(strategy); err != nil {
						t.Fatal(err)
					}
				}
				return fmt.Sprintf(`[{"Symbol":"BTCUSDT","Action":"open_long","Leverage":%d,"Notional":100,"Stop":40000,"Target":67500,"Reason":"test"}]`, test.leverage), nil
			}}
			at := &AutoTrader{id: id, userID: user, store: st, config: AutoTraderConfig{AIModel: "gemini", StrategyID: id}, trader: exchange, mcpClient: model, isRunning: true}
			err = at.runSniper()
			if (err == nil) != test.wantOrder || (submitted != nil) != test.wantOrder {
				t.Fatalf("error=%v, submitted=%v, expected order=%v", err, submitted, test.wantOrder)
			}
			if !slices.Equal(intervals, test.intervals) || test.external && calls != 0 {
				t.Fatalf("market intervals=%v, model calls=%d", intervals, calls)
			}
			if test.wantOrder && (submitted["qty"] != "0.01" || submitted["stopLoss"] != "40000" || submitted["takeProfit"] != "67500" || submitted["positionIdx"] != float64(0)) {
				t.Fatalf("incorrect protected order: %v", submitted)
			}
		})
	}
}

func fakeSniperResponse(r *http.Request, body string) *http.Response {
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}
}
