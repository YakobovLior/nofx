package bybit

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"nofx/store"
)

func SniperOrderTag(id string) string { return tag(id) }

// Read the complete requested window, including exchange-triggered stops.
func (t *BybitTrader) TelegramFills(ctx context.Context, start, end time.Time) ([]store.TelegramFill, error) {
	var out []store.TelegramFill
	cursor := ""
	seen := map[string]bool{}
	for page := 0; page < 200; page++ {
		p := map[string]any{"category": "linear", "execType": "Trade", "startTime": strconv.FormatInt(start.UnixMilli(), 10), "endTime": strconv.FormatInt(end.UnixMilli(), 10), "limit": "100"}
		if cursor != "" {
			p["cursor"] = cursor
		}
		r, err := t.client.NewUtaBybitServiceWithParams(p).GetTradeHistory(ctx)
		list, err := rows(r, err)
		if err != nil {
			return nil, fmt.Errorf("Bybit execution query failed")
		}
		for _, item := range list {
			m, ok := item.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("invalid execution")
			}
			str := func(k string) string { v, _ := m[k].(string); return v }
			ms, e := strconv.ParseInt(str("execTime"), 10, 64)
			f := store.TelegramFill{ExecID: str("execId"), Symbol: str("symbol"), Side: str("side"), LinkID: str("orderLinkId"), Qty: str("execQty"), ClosedQty: str("closedSize"), Price: str("execPrice"), ClosedPnL: str("closedPnl"), TimeMS: ms}
			if e != nil || f.ExecID == "" || f.Symbol == "" || (f.Side != "Buy" && f.Side != "Sell") || !dec(f.Qty).IsPositive() {
				return nil, fmt.Errorf("invalid execution")
			}
			out = append(out, f)
		}
		obj, _ := r.Result.(map[string]any)
		cursor, _ = obj["nextPageCursor"].(string)
		if cursor == "" {
			return out, nil
		}
		if seen[cursor] {
			return nil, fmt.Errorf("repeated execution cursor")
		}
		seen[cursor] = true
	}
	return nil, fmt.Errorf("execution pagination limit reached")
}
