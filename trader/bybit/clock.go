package bybit

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

// Sign all authenticated REST requests against Bybit's clock. This also
// covers SDK requests and manually signed history requests.
func (h *headerRoundTripper) signWithServerClock(req *http.Request) error {
	h.clockMu.Lock()
	defer h.clockMu.Unlock()
	now := time.Now().UnixMilli()
	age := now - h.clockSyncedAtMS
	if h.clockSyncedAtMS == 0 || age < 0 || age > 30000 {
		clockReq, err := http.NewRequestWithContext(req.Context(), http.MethodGet, demoURL+"/v5/market/time", nil)
		if err != nil {
			return err
		}
		start := time.Now().UnixMilli()
		resp, err := h.base.RoundTrip(clockReq)
		end := time.Now().UnixMilli()
		if err != nil {
			return fmt.Errorf("Bybit Demo clock sync failed: %w", err)
		}
		defer resp.Body.Close()
		var result struct {
			RetCode int   `json:"retCode"`
			Time    int64 `json:"time"`
		}
		if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&result) != nil || result.RetCode != 0 || result.Time <= 0 || end < start || end-start > 5000 {
			return fmt.Errorf("Bybit Demo clock sync invalid")
		}
		h.clockOffsetMS = result.Time - (start + (end-start)/2)
		h.clockSyncedAtMS = end
	}
	stamp := strconv.FormatInt(time.Now().UnixMilli()+h.clockOffsetMS, 10)
	window := req.Header.Get("X-BAPI-RECV-WINDOW")
	if window == "" {
		window = "5000"
		req.Header.Set("X-BAPI-RECV-WINDOW", window)
	}
	payload := req.URL.RawQuery
	if req.Method != http.MethodGet && req.Method != http.MethodDelete {
		if req.Body != nil {
			body, err := io.ReadAll(req.Body)
			req.Body.Close()
			if err != nil {
				return fmt.Errorf("read Bybit request: %w", err)
			}
			req.Body = io.NopCloser(bytes.NewReader(body))
			payload = string(body)
		} else {
			payload = ""
		}
	}
	mac := hmac.New(sha256.New, []byte(h.secretKey))
	mac.Write([]byte(stamp + req.Header.Get("X-BAPI-API-KEY") + window + payload))
	req.Header.Set("X-BAPI-TIMESTAMP", stamp)
	req.Header.Set("X-BAPI-SIGN", hex.EncodeToString(mac.Sum(nil)))
	return nil
}
