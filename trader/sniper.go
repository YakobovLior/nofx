package trader

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"nofx/kernel"
	"nofx/mcp/provider"
	"nofx/store"
	"nofx/trader/bybit"
)

var intervals = map[string]string{"1m": "1", "3m": "3", "5m": "5", "15m": "15", "30m": "30", "1h": "60", "2h": "120", "4h": "240", "6h": "360", "12h": "720", "1d": "D"}

const selectFrames = "You are Autonomous AI Sniper on Bybit Demo. Choose 1-4 distinct timeframes independently for each supplied symbol based on its ticker and position. Available: 1m 3m 5m 15m 30m 1h 2h 4h 6h 12h 1d. Return ONLY a JSON object mapping each exact symbol to its array of timeframes."
const chooseTrade = "Bybit Demo one-way USDT perpetuals. Decide when to enter and exit, leverage (integer 1 to each MaxLeverage), stop and target. Choose leverage with enough margin for the risk budget when feasible, while considering liquidation before the stop. NOFX sizes each entry using the configured riskPercent of wallet balance as planned loss at the stop, subject to available margin and contract limits. Candles oldest first: timestamp ms, open, high, low, close, volume. Consider spread, fees, funding and liquidation. Never add to positions. Use open_long/open_short only when flat, close_long for Buy, close_short for Sell, hold or wait otherwise. Exits close the entire position. Entries are market orders with mandatory attached stop and target prices. You may wait on all symbols. Return ONLY a JSON array with one object per symbol using exactly these fields: Symbol, Action, Leverage, Stop, Target, Reason (a brief rationale). Use numeric zeros for non-entry parameters."

type sniperView struct {
	Contract bybit.Contract
	Ticker   map[string]string
	Position bybit.Exposure
	Candles  map[string][][]string
}

// ReloadSniperInterval wakes the scheduler after a persisted interval change.
func (at *AutoTrader) ReloadSniperInterval() {
	if at.id != store.SniperID(at.userID) {
		return
	}
	select {
	case at.sniperIntervalChanged <- struct{}{}:
	default:
	}
}

func (at *AutoTrader) sniperInterval(fallback time.Duration) time.Duration {
	if at.store == nil {
		return fallback
	}
	bot, err := at.store.Trader().GetByID(at.id)
	if err != nil || !store.ValidSniperInterval(bot.ScanIntervalMinutes) {
		return fallback
	}
	return time.Duration(bot.ScanIntervalMinutes) * time.Minute
}

func decodeSniper(raw string, v any) error {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "```") {
		s = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(s, "```"), "json"), "```")
	}
	d := json.NewDecoder(strings.NewReader(s))
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		return fmt.Errorf("invalid Gemini JSON")
	}
	return nil
}

func validateFrames(plan map[string][]string, views map[string]*sniperView) error {
	if len(plan) != len(views) {
		return fmt.Errorf("incomplete timeframe selection")
	}
	for s, frames := range plan {
		if views[s] == nil || len(frames) < 1 || len(frames) > 4 {
			return fmt.Errorf("invalid timeframe selection")
		}
		for i, f := range frames {
			if intervals[f] == "" || slices.Contains(frames[:i], f) {
				return fmt.Errorf("invalid timeframe")
			}
		}
	}
	return nil
}
func validateActions(orders []bybit.SniperOrder, views map[string]*sniperView) error {
	if len(orders) != len(views) {
		return fmt.Errorf("incomplete action set")
	}
	seen := map[string]bool{}
	for _, o := range orders {
		v := views[o.Symbol]
		if v == nil || seen[o.Symbol] {
			return fmt.Errorf("unknown or repeated symbol")
		}
		seen[o.Symbol] = true
		switch o.Action {
		case "open_long", "open_short":
			if v.Position.Side != "" || o.Leverage < 1 || o.Leverage > 20 || o.Leverage > v.Contract.MaxLeverage || o.Stop <= 0 || o.Target <= 0 {
				return fmt.Errorf("invalid entry for %s", o.Symbol)
			}
		case "close_long", "close_short":
			if !(o.Action == "close_long" && v.Position.Side == "Buy" || o.Action == "close_short" && v.Position.Side == "Sell") {
				return fmt.Errorf("no matching position")
			}
		case "wait", "hold":
		default:
			return fmt.Errorf("unsupported action")
		}
	}
	return nil
}

func (at *AutoTrader) sniperActive(raw string) bool {
	at.isRunningMutex.RLock()
	running := at.isRunning
	at.isRunningMutex.RUnlock()
	if !running {
		return false
	}
	s, e := at.store.Strategy().Get(at.userID, at.config.StrategyID)
	return e == nil && s.Config == raw
}

// A fixed scheduler wakes the agent. Only the first Gemini call determines
// which candles to fetch; no fixed candle interval or signal board is used.
func (at *AutoTrader) runSniper() (err error) {
	rec := &store.DecisionRecord{SystemPrompt: selectFrames + "\n" + chooseTrade}
	defer func() {
		rec.Success = err == nil
		if err != nil {
			rec.ErrorMessage = err.Error()
		}
		if e := at.saveDecision(rec); err == nil {
			err = e
		}
	}()
	b, ok := at.trader.(*bybit.BybitTrader)
	if !ok || at.config.AIModel != "gemini" || at.store == nil {
		return fmt.Errorf("Sniper requires Gemini and Bybit Demo")
	}
	s, err := at.store.Strategy().Get(at.userID, at.config.StrategyID)
	if err != nil {
		return err
	}
	cfg, err := s.ParseConfig()
	if err != nil || cfg.CoinSource.SourceType != "static" {
		return fmt.Errorf("invalid Sniper strategy")
	}
	symbols, err := store.SniperSymbols(cfg.CoinSource.StaticCoins)
	if err != nil {
		return err
	}
	if len(symbols) == 0 {
		rec.ExecutionLog = []string{"Empty watchlist. Skipped."}
		return nil
	}
	rec.CandidateCoins = symbols
	bal, err := b.GetBalance()
	if err != nil {
		return err
	}
	equity, _ := bal["totalEquity"].(float64)
	avail, _ := bal["availableBalance"].(float64)
	if equity <= 0 {
		return fmt.Errorf("no demo equity")
	}
	sniperConfig, err := at.store.Trader().GetByID(at.id)
	if err != nil || sniperConfig.UserID != at.userID || !store.ValidSniperRiskPercent(sniperConfig.SniperRiskPercent) || !store.ValidSniperRewardRisk(sniperConfig.SniperMinRewardRisk, sniperConfig.SniperMaxRewardRisk) {
		return fmt.Errorf("invalid Sniper risk setting")
	}
	rec.AccountState = store.AccountSnapshot{TotalBalance: equity, AvailableBalance: avail}
	views := map[string]*sniperView{}
	for _, sym := range symbols {
		pos, e := b.Exposure(at.id, sym)
		if e != nil {
			rec.ExecutionLog = append(rec.ExecutionLog, sym+" skipped: "+e.Error())
			continue
		}
		c, e := b.Contract(sym)
		if e != nil {
			return e
		}
		ticker, e := b.SniperTicker(sym)
		if e != nil {
			return e
		}
		views[sym] = &sniperView{c, ticker, pos, map[string][][]string{}}
		if pos.Side != "" {
			rec.AccountState.PositionCount++
		}
	}
	at.saveEquitySnapshot(&kernel.Context{Account: kernel.AccountInfo{TotalEquity: equity, AvailableBalance: avail, PositionCount: rec.AccountState.PositionCount}})
	if len(views) == 0 {
		return fmt.Errorf("no verified symbols available")
	}
	ask := func(prompt string, out any) error {
		if !at.sniperActive(s.Config) {
			return fmt.Errorf("stopped or watchlist changed")
		}
		data, e := json.Marshal(map[string]any{"equity": equity, "wallet_balance": bal["walletRiskBalance"], "riskPercent": sniperConfig.SniperRiskPercent, "minRewardRisk": sniperConfig.SniperMinRewardRisk, "maxRewardRisk": sniperConfig.SniperMaxRewardRisk, "available": avail, "markets": views})
		if e != nil {
			return e
		}
		start := time.Now()
		reply, e := at.mcpClient.CallWithMessages(prompt, string(data))
		rec.AIRequestDurationMs += time.Since(start).Milliseconds()
		if e != nil {
			return fmt.Errorf("Gemini call failed: %w", e)
		}
		rec.InputPrompt = string(data)
		rec.RawResponse = reply
		return decodeSniper(reply, out)
	}
	var frames map[string][]string
	if e := ask(selectFrames, &frames); e != nil {
		return e
	}
	if e := validateFrames(frames, views); e != nil {
		return e
	}
	for _, sym := range symbols {
		for _, f := range frames[sym] {
			data, e := b.SniperCandles(sym, intervals[f])
			if e != nil {
				return e
			}
			views[sym].Candles[f] = data
		}
		if len(frames[sym]) > 0 {
			rec.ExecutionLog = append(rec.ExecutionLog, sym+" · "+strings.Join(frames[sym], ", "))
		}
	}
	var orders []bybit.SniperOrder
	if e := ask(chooseTrade+" Select a take-profit whose distance from entry is within minRewardRisk to maxRewardRisk times the stop distance. Wait if no credible target fits.", &orders); e != nil {
		return e
	}
	if e := validateActions(orders, views); e != nil {
		return e
	}
	rec.DecisionJSON = rec.RawResponse
	// Prioritize reducing exposure before allocating available margin.
	slices.SortStableFunc(orders, func(a, b bybit.SniperOrder) int {
		closeA, closeB := strings.HasPrefix(a.Action, "close_"), strings.HasPrefix(b.Action, "close_")
		if closeA == closeB {
			return 0
		}
		if closeA {
			return -1
		}
		return 1
	})
	for _, o := range orders {
		v := views[o.Symbol]
		act := store.DecisionAction{Symbol: o.Symbol, Action: o.Action, Leverage: o.Leverage, StopLoss: o.Stop, TakeProfit: o.Target, Timestamp: time.Now().UTC(), Reasoning: fmt.Sprintf("%s · %.2f USDT · %s", strings.Join(frames[o.Symbol], "/"), o.Notional, o.Reason), Success: true}
		if o.Action != "hold" && o.Action != "wait" {
			oid, e := func() (string, error) {
				store.SniperGate.Lock()
				defer store.SniperGate.Unlock()
				cfg, err := at.store.Trader().GetByID(at.id)
				if err != nil || cfg.UserID != at.userID || !store.ValidSniperRiskPercent(cfg.SniperRiskPercent) || !store.ValidSniperRewardRisk(cfg.SniperMinRewardRisk, cfg.SniperMaxRewardRisk) {
					return "", fmt.Errorf("invalid Sniper risk setting")
				}
				return b.SubmitSniper(at.id, v.Contract, &o, v.Position, cfg.SniperRiskPercent, cfg.SniperMinRewardRisk, cfg.SniperMaxRewardRisk, func() bool { return at.sniperActive(s.Config) })
			}()
			if e != nil {
				if errors.Is(e, bybit.ErrRewardRisk) {
					act.Success = false
					act.Error = e.Error()
					rec.Decisions = append(rec.Decisions, act)
					rec.ExecutionLog = append(rec.ExecutionLog, o.Symbol+" skipped: "+e.Error())
					continue
				}
				if reason := sniperFailureReason(e); reason != "" {
					model := at.config.CustomModelName
					if model == "" {
						model = provider.DefaultGeminiModel
					}
					if err := at.store.QueueTelegramFailure(at.userID, at.id, o.Symbol, "ORDER FAILED", reason, model); err != nil {
						at.logWarnf("Could not queue Telegram failure alert")
					}
				}
				act.Success = false
				act.Error = e.Error()
				rec.Decisions = append(rec.Decisions, act)
				return e
			}
			model := at.config.CustomModelName
			if model == "" {
				model = provider.DefaultGeminiModel
			}
			if err := at.store.SaveTelegramOrderContext(store.TelegramOrderContext{UserID: at.userID, TraderID: at.id, OrderID: oid, Symbol: o.Symbol, Action: o.Action, Model: model, Reason: o.Reason, Leverage: o.Leverage, Stop: o.Stop, Target: o.Target}); err != nil {
				at.logWarnf("Could not save Telegram order context")
			}
			act.Reasoning = fmt.Sprintf("%s · %.2f USDT · %s", strings.Join(frames[o.Symbol], "/"), o.Notional, o.Reason)
			rec.ExecutionLog = append(rec.ExecutionLog, o.Symbol+" submitted "+oid)
		}
		rec.Decisions = append(rec.Decisions, act)
	}
	return nil
}

// Never include raw transport errors or credentials in Telegram messages.
func sniperFailureReason(err error) string {
	if err == nil {
		return ""
	}
	e := strings.ToLower(err.Error())
	switch {
	case strings.Contains(e, "permission withdrawn"):
		return ""
	case strings.Contains(e, "code 110007"), strings.Contains(e, "code 110012"), strings.Contains(e, "code 110004"), strings.Contains(e, "ab not enough"), strings.Contains(e, "insufficient") && (strings.Contains(e, "margin") || strings.Contains(e, "balance")), strings.Contains(e, "required margin exceeds available"):
		return "Insufficient available margin"
	case strings.Contains(e, "bybit rejected order"), strings.Contains(e, "order placement failed:"):
		return "Bybit rejected the order"
	case strings.Contains(e, "quantity outside contract limits"):
		return "Quantity outside Bybit contract limits"
	case strings.Contains(e, "invalid protection levels"):
		return "Invalid stop-loss or take-profit levels"
	case strings.Contains(e, "position changed"), strings.Contains(e, "symbol no longer flat"):
		return "Position changed or ownership could not be verified"
	case strings.Contains(e, "failed to set leverage"):
		return "Could not set requested leverage"
	default:
		return "Order attempt failed; check NOFX logs and Bybit Demo for status"
	}
}
