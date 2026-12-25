package bybit

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type demoTransport func(*http.Request) (*http.Response, error)

func (f demoTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDemoOnlyOrderLifecycle(t *testing.T) {
	b := NewBybitTrader("fake-key", "fake-secret")

	seen := map[string]int{}
	var orders []string
	b.client.HTTPClient.Transport.(*headerRoundTripper).base = demoTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || r.URL.Host != "api-demo.bybit.com" {
			t.Fatalf("unexpected URL %s", r.URL)
		}
		path := r.URL.Path
		seen[path]++
		if path == "/v5/market/time" {
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(fmt.Sprintf(`{"retCode":0,"time":%d}`, time.Now().UnixMilli()))), Request: r}, nil
		}
		if !strings.HasPrefix(path, "/v5/market/") && (r.Header.Get("X-BAPI-SIGN") == "" || r.Header.Get("X-BAPI-API-KEY") != "fake-key") {
			t.Errorf("unsigned request %s", path)
		}
		if path == "/v5/order/create" {
			var o struct {
				Category, Symbol, Side string
				ReduceOnly             bool
			}
			if err := json.NewDecoder(r.Body).Decode(&o); err != nil {
				t.Fatal(err)
			}
			if o.Category != "linear" || o.Symbol != "BTCUSDT" {
				t.Fatalf("unexpected order %+v", o)
			}
			if o.ReduceOnly {
				o.Side += "-reduce"
			}
			orders = append(orders, o.Side)
		}
		body := `{"retCode":0,"retMsg":"OK","result":{"orderId":"demo-id","list":[]}}`
		if path == "/v5/market/instruments-info" {
			body = `{"retCode":0,"result":{"list":[{"lotSizeFilter":{"qtyStep":"0.001"}}]}}`
		}
		if path == "/v5/market/tickers" {
			body = `{"retCode":0,"result":{"list":[{"lastPrice":"50000"}]}}`
		}
		if path == "/v5/account/wallet-balance" {
			body = `{"retCode":0,"result":{"list":[{"totalEquity":"1000","totalAvailableBalance":"950"}]}}`
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err := b.GetBalance()
	check(err)
	_, err = b.GetPositions()
	check(err)
	_, err = b.OpenLong("BTCUSDT", 0.01, 2)
	check(err)
	check(b.SetStopLoss("BTCUSDT", "LONG", 0.01, 49000))
	check(b.SetTakeProfit("BTCUSDT", "LONG", 0.01, 52000))
	_, err = b.CloseLong("BTCUSDT", 0.01)
	check(err)
	_, err = b.OpenShort("BTCUSDT", 0.01, 2)
	check(err)
	_, err = b.CloseShort("BTCUSDT", 0.01)
	check(err)
	_, err = b.GetTrades(time.Now(), 10)
	check(err)
	_, err = b.GetClosedPnL(time.Now(), 10)
	check(err)
	if strings.Join(orders, ",") != "Buy,Sell-reduce,Sell-reduce,Sell-reduce,Sell,Buy-reduce" {
		t.Fatalf("orders: %v", orders)
	}
	for _, path := range []string{"market/instruments-info", "account/wallet-balance", "position/list", "position/set-leverage", "order/cancel-all", "execution/list", "position/closed-pnl"} {
		if seen["/v5/"+path] == 0 {
			t.Errorf("missing %s", path)
		}
	}
}

func TestDemoOnlyNoFallback(t *testing.T) {
	b := NewBybitTrader("fake", "fake")
	calls := 0
	b.client.HTTPClient.Transport.(*headerRoundTripper).base = demoTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 307, Header: http.Header{"Location": {"https://api.bybit.com/v5/order/create"}}, Body: http.NoBody, Request: r}, nil
	})
	for _, url := range []string{"https://api.bybit.com", "https://api-testnet.bybit.com", "http://api-demo.bybit.com", "https://api-demo.bybit.com.example.org"} {
		b.client.BaseURL = url
		if _, err := b.GetPositions(); err == nil {
			t.Fatalf("accepted %s", url)
		}
	}
	if calls != 0 {
		t.Fatal("non-demo request reached transport")
	}
	b.client.BaseURL = demoURL
	if _, err := b.GetPositions(); err == nil || calls != 1 {
		t.Fatalf("redirect should fail without retry: calls=%d err=%v", calls, err)
	}
}
