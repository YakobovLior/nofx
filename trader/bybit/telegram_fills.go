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
			f := store.TelegramFill{ExecID: str("execId"), Symbol: str("symbol"), Side: str("side"), LinkID: str("orderLinkId"), Qty: str("execQty"), ClosedQty: str("closedSize"), Price: str("execPrice"), ClosedPnL: str("closedPnl"), OrderID: str("orderId"), CloseType: str("stopOrderType"), TimeMS: ms}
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

// Bybit records conditional order creation type in order history.
func (t *BybitTrader) TelegramCloseType(ctx context.Context, symbol, orderID string) (string, error) {
	if orderID == "" {
		return "", fmt.Errorf("missing order ID")
	}
	r, err := t.client.NewUtaBybitServiceWithParams(map[string]any{"category": "linear", "symbol": symbol, "orderId": orderID, "limit": "1"}).GetOrderHistory(ctx)
	list, err := rows(r, err)
	if err != nil || len(list) != 1 {
		return "", fmt.Errorf("order history unavailable")
	}
	m, _ := list[0].(map[string]any)
	if m["orderId"] != orderID {
		return "", fmt.Errorf("order mismatch")
	}
	stop, _ := m["stopOrderType"].(string)
	create, _ := m["createType"].(string)
	if stop == "StopLoss" || stop == "PartialStopLoss" || stop == "TakeProfit" || stop == "PartialTakeProfit" || stop == "TrailingStop" {
		return stop, nil
	}
	return create, nil
}

// Closed P&L is provided by the position history endpoint, not executions.
func (t *BybitTrader) TelegramClosedPnL(ctx context.Context, symbol, orderID string, at time.Time) (string, error) {
	end := time.Now().UTC()
	start := at.Add(-time.Hour)
	if end.Sub(start) > 7*24*time.Hour {
		start = end.Add(-7*24*time.Hour + time.Minute)
	}
	p := map[string]any{"category": "linear", "symbol": symbol, "startTime": strconv.FormatInt(start.UnixMilli(), 10), "endTime": strconv.FormatInt(end.UnixMilli(), 10), "limit": "100"}
	r, err := t.client.NewUtaBybitServiceWithParams(p).GetClosePnl(ctx)
	list, err := rows(r, err)
	if err != nil {
		return "", fmt.Errorf("closed P&L query failed")
	}
	for _, v := range list {
		m, _ := v.(map[string]any)
		if m["orderId"] == orderID {
			pnl, _ := m["closedPnl"].(string)
			if _, err := strconv.ParseFloat(pnl, 64); err == nil {
				return pnl, nil
			}
		}
	}
	return "", fmt.Errorf("closed P&L not yet available")
}
