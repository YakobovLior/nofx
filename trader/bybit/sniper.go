package bybit

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	sdk "github.com/bybit-exchange/bybit.go.api"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

type Contract struct {
	Symbol                               string
	MaxLeverage                          int
	Tick, Step, MinQty, MinValue, MaxQty decimal.Decimal
}

func rows(r *sdk.ServerResponse, err error) ([]any, error) {
	if err != nil {
		return nil, err
	}
	if r == nil || r.RetCode != 0 {
		return nil, fmt.Errorf("Bybit Demo rejected query")
	}
	obj, _ := r.Result.(map[string]any)
	list, ok := obj["list"].([]any)
	if !ok {
		return nil, fmt.Errorf("missing Bybit list")
	}
	return list, nil
}
func dec(v any) decimal.Decimal { d, _ := decimal.NewFromString(fmt.Sprint(v)); return d }

func (t *BybitTrader) Contract(symbol string) (Contract, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	list, err := rows(t.client.NewUtaBybitServiceWithParams(map[string]any{"category": "linear", "symbol": symbol}).GetInstrumentInfo(ctx))
	if err != nil {
		return Contract{}, err
	}
	if len(list) != 1 {
		return Contract{}, fmt.Errorf("unknown contract %s", symbol)
	}
	m, _ := list[0].(map[string]any)
	if m["symbol"] != symbol || m["status"] != "Trading" || m["contractType"] != "LinearPerpetual" || m["settleCoin"] != "USDT" || m["quoteCoin"] != "USDT" {
		return Contract{}, fmt.Errorf("%s is not an active USDT perpetual", symbol)
	}
	lot, _ := m["lotSizeFilter"].(map[string]any)
	price, _ := m["priceFilter"].(map[string]any)
	lev, _ := m["leverageFilter"].(map[string]any)
	c := Contract{symbol, min(20, int(dec(lev["maxLeverage"]).IntPart())), dec(price["tickSize"]), dec(lot["qtyStep"]), dec(lot["minOrderQty"]), dec(lot["minNotionalValue"]), dec(lot["maxMktOrderQty"])}
	if c.MaxLeverage < 1 || !c.Step.IsPositive() || !c.Tick.IsPositive() || !c.MinQty.IsPositive() || !c.MaxQty.IsPositive() || !c.MinValue.IsPositive() {
		return Contract{}, fmt.Errorf("missing contract limits for %s", symbol)
	}
	return c, nil
}

func (t *BybitTrader) SniperCandles(symbol, interval string) ([][]string, error) {
	list, err := rows(t.client.NewUtaBybitServiceWithParams(map[string]any{"category": "linear", "symbol": symbol, "interval": interval, "limit": "31"}).GetMarketKline(context.Background()))
	if err != nil {
		return nil, err
	}
	if len(list) < 11 {
		return nil, fmt.Errorf("insufficient candles for %s", symbol)
	}
	// Bybit returns newest first. Omit the forming candle.
	var data [][]string
	for i := len(list) - 1; i > 0; i-- {
		row, _ := list[i].([]any)
		if len(row) < 6 {
			return nil, fmt.Errorf("incomplete candle")
		}
		fields := []string{}
		for _, v := range row[:6] {
			s, _ := v.(string)
			n, e := strconv.ParseFloat(s, 64)
			if e != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 {
				return nil, fmt.Errorf("bad candle value")
			}
			fields = append(fields, s)
		}
		data = append(data, fields)
	}
	return data, nil
}

func tag(id string) string { return fmt.Sprintf("sn-%x-", sha256.Sum256([]byte(id)))[:15] }

type Exposure struct {
	Side                      string
	Size, Entry, Stop, Target string
	Seq                       string
}

// Never adopt another bot's position. Require a one-way position and an
// opening fill from this trader matching the current sequence and quantity.
func (t *BybitTrader) Exposure(id, symbol string) (Exposure, error) {
	p := map[string]any{"category": "linear", "symbol": symbol}
	list, err := rows(t.client.NewUtaBybitServiceWithParams(p).GetPositionList(context.Background()))
	if err != nil {
		return Exposure{}, err
	}
	if len(list) != 1 {
		return Exposure{}, fmt.Errorf("expected one-way position data")
	}
	m, _ := list[0].(map[string]any)
	if m["symbol"] != symbol || m["positionIdx"] != float64(0) {
		return Exposure{}, fmt.Errorf("requires one-way mode")
	}
	size, e := decimal.NewFromString(fmt.Sprint(m["size"]))
	if e != nil || size.IsNegative() {
		return Exposure{}, fmt.Errorf("invalid position size")
	}
	if size.IsZero() {
		orders, e := rows(t.client.NewUtaBybitServiceWithParams(p).GetOpenOrders(context.Background()))
		if e != nil || len(orders) > 0 {
			return Exposure{}, fmt.Errorf("open orders present or unverified")
		}
		return Exposure{}, nil
	}
	fills, e := rows(t.client.NewUtaBybitServiceWithParams(map[string]any{"category": "linear", "symbol": symbol, "limit": "100", "execType": "Trade"}).GetTradeHistory(context.Background()))
	if e != nil {
		return Exposure{}, e
	}
	var total decimal.Decimal
	for _, item := range fills {
		f, _ := item.(map[string]any)
		if f["seq"] != m["seq"] {
			continue
		}
		if f["symbol"] != symbol || f["side"] != m["side"] || !strings.HasPrefix(fmt.Sprint(f["orderLinkId"]), tag(id)) || !dec(f["closedSize"]).IsZero() {
			return Exposure{}, fmt.Errorf("external position")
		}
		total = total.Add(dec(f["execQty"]))
	}
	side, _ := m["side"].(string)
	if (side != "Buy" && side != "Sell") || !total.Equal(size) || !dec(m["seq"]).IsPositive() {
		return Exposure{}, fmt.Errorf("position ownership unverified")
	}
	return Exposure{side, size.String(), fmt.Sprint(m["avgPrice"]), fmt.Sprint(m["stopLoss"]), fmt.Sprint(m["takeProfit"]), fmt.Sprint(m["seq"])}, nil
}

type SniperOrder struct {
	Symbol                 string
	Action                 string
	Leverage               int
	Notional, Stop, Target float64
	Reason                 string
}

// riskNotional sizes against the rounded stop. Available margin and contract
// limits may reduce the result below the planned risk budget.
func (c Contract) riskNotional(o SniperOrder, price, wallet, available, riskPercent float64) (float64, error) {
	if math.IsNaN(riskPercent) || math.IsInf(riskPercent, 0) || riskPercent < 0.1 || riskPercent > 100 || math.IsNaN(price) || math.IsInf(price, 0) || math.IsNaN(wallet) || math.IsInf(wallet, 0) || math.IsNaN(available) || math.IsInf(available, 0) || math.IsNaN(o.Stop) || math.IsInf(o.Stop, 0) || price <= 0 || wallet <= 0 || available <= 0 || o.Leverage < 1 || o.Leverage > c.MaxLeverage || o.Leverage > 20 || !c.Tick.IsPositive() || !c.Step.IsPositive() {
		return 0, fmt.Errorf("invalid risk sizing inputs")
	}
	stop := decimal.NewFromFloat(o.Stop).Div(c.Tick).Round(0).Mul(c.Tick)
	p := decimal.NewFromFloat(price)
	distance := p.Sub(stop).Abs()
	if !stop.IsPositive() || distance.IsZero() || (o.Action == "open_long" && !stop.LessThan(p)) || (o.Action == "open_short" && !stop.GreaterThan(p)) {
		return 0, fmt.Errorf("invalid protection levels")
	}
	// Quantity * price distance is the estimated loss at the stop.
	qty := decimal.NewFromFloat(wallet).Mul(decimal.NewFromFloat(riskPercent).Div(decimal.NewFromInt(100))).Div(distance)
	marginQty := decimal.NewFromFloat(available).Mul(decimal.NewFromFloat(0.9)).Mul(decimal.NewFromInt(int64(o.Leverage))).Div(p)
	qty = decimal.Min(qty, marginQty, c.MaxQty).Div(c.Step).Floor().Mul(c.Step)
	if qty.LessThan(c.MinQty) || qty.Mul(p).LessThan(c.MinValue) {
		return 0, fmt.Errorf("quantity outside contract limits")
	}
	return qty.Mul(p).InexactFloat64(), nil
}

var ErrRewardRisk = errors.New("entry outside configured reward-to-risk range")

func (c Contract) entry(o SniperOrder, price, equity, available, minRR, maxRR float64) (map[string]any, error) {
	if c.Symbol != o.Symbol || price <= 0 || o.Notional <= 0 || o.Leverage < 1 || o.Leverage > 20 || o.Leverage > c.MaxLeverage {
		return nil, fmt.Errorf("invalid symbol, price, size or leverage")
	}
	side := "Buy"
	if o.Action == "open_short" {
		side = "Sell"
	} else if o.Action != "open_long" {
		return nil, fmt.Errorf("invalid entry")
	}
	qty := decimal.NewFromFloat(o.Notional).Div(decimal.NewFromFloat(price)).Div(c.Step).Floor().Mul(c.Step)
	if qty.LessThan(c.MinQty) || qty.GreaterThan(c.MaxQty) || qty.Mul(decimal.NewFromFloat(price)).LessThan(c.MinValue) {
		return nil, fmt.Errorf("quantity outside contract limits")
	}
	tick := func(v float64) decimal.Decimal { return decimal.NewFromFloat(v).Div(c.Tick).Round(0).Mul(c.Tick) }
	sl, tp := tick(o.Stop), tick(o.Target)
	stop, target := sl.InexactFloat64(), tp.InexactFloat64()
	if stop <= 0 || target <= 0 || (side == "Buy" && !(stop < price && price < target)) || (side == "Sell" && !(target < price && price < stop)) {
		return nil, fmt.Errorf("invalid protection levels")
	}
	if math.IsNaN(minRR) || math.IsInf(minRR, 0) || math.IsNaN(maxRR) || math.IsInf(maxRR, 0) || minRR <= 0 || maxRR < minRR {
		return nil, fmt.Errorf("invalid reward-to-risk settings")
	}
	entryPrice := decimal.NewFromFloat(price)
	risk := entryPrice.Sub(sl).Abs()
	reward := tp.Sub(entryPrice).Abs()
	if reward.LessThan(risk.Mul(decimal.NewFromFloat(minRR))) || reward.GreaterThan(risk.Mul(decimal.NewFromFloat(maxRR))) {
		return nil, ErrRewardRisk
	}
	// Preserve Gemini's chosen size and keep margin headroom.
	if equity <= 0 || available <= 0 || o.Notional/float64(o.Leverage) > available*0.9 {
		return nil, fmt.Errorf("required margin exceeds available demo budget")
	}
	return map[string]any{"category": "linear", "symbol": o.Symbol, "orderType": "Market", "positionIdx": 0, "side": side, "qty": qty.String(), "stopLoss": sl.String(), "takeProfit": tp.String(), "tpslMode": "Full", "slTriggerBy": "MarkPrice", "tpTriggerBy": "MarkPrice"}, nil
}

// Submit with attached protection, never cancel existing orders or fall back
// to the legacy open path (which tolerates failed leverage changes).
func (t *BybitTrader) SubmitSniper(id string, c Contract, o *SniperOrder, prior Exposure, riskPercent, minRR, maxRR float64, allowed func() bool) (string, error) {
	if c.Symbol != o.Symbol {
		return "", fmt.Errorf("contract mismatch")
	}
	t.clearCache()
	current, e := t.Exposure(id, o.Symbol)
	if e != nil || current != prior {
		return "", fmt.Errorf("position changed or not owned")
	}
	var p map[string]any
	if current.Side != "" {
		side := "Sell"
		if current.Side == "Sell" {
			side = "Buy"
		}
		if !(current.Side == "Buy" && o.Action == "close_long" || current.Side == "Sell" && o.Action == "close_short") {
			return "", fmt.Errorf("close direction mismatch")
		}
		p = map[string]any{"category": "linear", "symbol": o.Symbol, "orderType": "Market", "positionIdx": 0, "side": side, "qty": current.Size, "reduceOnly": true}
	} else {
		b, err := t.GetBalance()
		if err != nil {
			return "", err
		}
		price, err := t.GetMarketPrice(o.Symbol)
		if err != nil {
			return "", err
		}
		equity, _ := b["totalEquity"].(float64)
		avail, _ := b["availableBalance"].(float64)
		wallet, _ := b["walletRiskBalance"].(float64)
		o.Notional, err = c.riskNotional(*o, price, wallet, avail, riskPercent)
		if err != nil {
			return "", err
		}
		p, err = c.entry(*o, price, equity, avail, minRR, maxRR)
		if err != nil {
			return "", err
		}
		// Record the tick-rounded protection prices actually submitted.
		o.Stop = dec(p["stopLoss"]).InexactFloat64()
		o.Target = dec(p["takeProfit"]).InexactFloat64()
		if !allowed() {
			return "", fmt.Errorf("permission withdrawn")
		}
		if err = t.SetLeverage(o.Symbol, o.Leverage); err != nil {
			return "", err
		}
		if now, err := t.Exposure(id, o.Symbol); err != nil || now != prior {
			return "", fmt.Errorf("symbol no longer flat")
		}
	}
	if !allowed() {
		return "", fmt.Errorf("permission withdrawn")
	}
	p["orderLinkId"] = tag(id) + uuid.NewString()[:20]
	r, err := t.client.NewUtaBybitServiceWithParams(p).PlaceOrder(context.Background())
	if err != nil {
		return "", err
	}
	if r != nil && r.RetCode != 0 {
		return "", fmt.Errorf("Bybit rejected order (code %d): %s", r.RetCode, r.RetMsg)
	}
	t.clearCache()
	order, err := t.parseOrderResult(r)
	if err != nil {
		return "", err
	}
	oid, _ := order["orderId"].(string)
	if oid == "" {
		return "", fmt.Errorf("missing order acknowledgement")
	}
	return oid, nil
}

func (t *BybitTrader) SniperTicker(symbol string) (map[string]string, error) {
	l, e := rows(t.client.NewUtaBybitServiceWithParams(map[string]any{"category": "linear", "symbol": symbol}).GetMarketTickers(context.Background()))
	if e != nil || len(l) != 1 {
		return nil, fmt.Errorf("missing ticker %s", symbol)
	}
	m, _ := l[0].(map[string]any)
	if m["symbol"] != symbol || !dec(m["lastPrice"]).IsPositive() {
		return nil, fmt.Errorf("invalid ticker")
	}
	out := map[string]string{}
	for _, k := range []string{"lastPrice", "markPrice", "price24hPcnt", "highPrice24h", "lowPrice24h", "turnover24h", "fundingRate", "openInterestValue", "bid1Price", "ask1Price"} {
		out[k] = dec(m[k]).String()
	}
	return out, nil
}
