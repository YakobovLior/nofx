package bybit

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestDemoClockSignsRequests(t *testing.T) {
	serverOffset := int64(90000)
	syncs, sent := 0, 0
	h := &headerRoundTripper{secretKey: "secret"}
	h.base = demoTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/v5/market/time" {
			syncs++
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(fmt.Sprintf(`{"retCode":0,"time":%d}`, time.Now().UnixMilli()+serverOffset)))}, nil
		}
		sent++
		stamp, err := strconv.ParseInt(r.Header.Get("X-BAPI-TIMESTAMP"), 10, 64)
		if err != nil || stamp-time.Now().UnixMilli() < serverOffset-1000 {
			t.Fatalf("bad timestamp %d", stamp)
		}
		payload := r.URL.RawQuery
		if r.Method == http.MethodPost {
			b, _ := io.ReadAll(r.Body)
			payload = string(b)
		}
		mac := hmac.New(sha256.New, []byte("secret"))
		mac.Write([]byte(fmt.Sprint(stamp) + "key5000" + payload))
		if r.Header.Get("X-BAPI-SIGN") != hex.EncodeToString(mac.Sum(nil)) {
			t.Fatal("bad signature")
		}
		return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
	})
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		req, _ := http.NewRequest(method, demoURL+"/v5/order/create?a=1", strings.NewReader(`{"qty":"1"}`))
		req.Header.Set("X-BAPI-API-KEY", "key")
		if _, err := h.RoundTrip(req); err != nil {
			t.Fatal(err)
		}
	}
	if syncs != 1 || sent != 2 {
		t.Fatalf("syncs=%d sent=%d", syncs, sent)
	}
}

func TestDemoClockFailureBlocksOrder(t *testing.T) {
	h := &headerRoundTripper{secretKey: "secret", base: demoTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/v5/market/time" {
			t.Fatal("order sent without clock sync")
		}
		return &http.Response{StatusCode: 503, Body: http.NoBody}, nil
	})}
	req, _ := http.NewRequest(http.MethodPost, demoURL+"/v5/order/create", nil)
	req.Header.Set("X-BAPI-API-KEY", "key")
	if _, err := h.RoundTrip(req); err == nil {
		t.Fatal("expected clock failure")
	}
}
