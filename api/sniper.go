package api

import (
	"errors"
	"net/http"
	"slices"
	"time"

	"nofx/store"
	"nofx/trader/bybit"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type sniperState struct {
	Symbols       []string              `json:"symbols"`
	Created       bool                  `json:"created"`
	Running       bool                  `json:"running"`
	Model         string                `json:"model,omitempty"`
	Interval      int                   `json:"interval"`
	RiskPercent   float64               `json:"riskPercent"`
	MinRewardRisk float64               `json:"minRewardRisk"`
	MaxRewardRisk float64               `json:"maxRewardRisk"`
	Last          *store.DecisionRecord `json:"last,omitempty"`
}

func (s *Server) sniperState(user string) (sniperState, error) {
	state := sniperState{Symbols: []string{}, Interval: store.SniperDefaultInterval, RiskPercent: store.SniperDefaultRiskPercent}
	state.MinRewardRisk = store.SniperDefaultMinRewardRisk
	state.MaxRewardRisk = store.SniperDefaultMaxRewardRisk
	id := store.SniperID(user)
	strategy, e := s.store.Strategy().Get(user, id)
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return state, nil
	}
	if e != nil {
		return state, e
	}
	cfg, e := strategy.ParseConfig()
	if e != nil {
		return state, e
	}
	state.Symbols, e = store.SniperSymbols(cfg.CoinSource.StaticCoins)
	if e != nil {
		return state, e
	}
	tr, e := s.store.Trader().GetByID(id)
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return state, nil
	}
	if e != nil || tr.UserID != user || tr.StrategyID != id {
		return state, errors.New("invalid trader binding")
	}
	state.Created = true
	state.Running = tr.IsRunning
	state.Interval = tr.ScanIntervalMinutes
	state.RiskPercent = tr.SniperRiskPercent
	state.MinRewardRisk = tr.SniperMinRewardRisk
	state.MaxRewardRisk = tr.SniperMaxRewardRisk
	model, err := s.store.AIModel().Get(user, tr.AIModelID)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return state, err
	}
	if model != nil && model.Provider == "gemini" {
		state.Model = model.CustomModelName
	}
	records, e := s.store.Decision().GetLatestRecords(id, 1)
	if e != nil {
		return state, e
	}
	if len(records) > 0 {
		state.Last = records[0]
		state.Last.InputPrompt = ""
		state.Last.RawResponse = ""
		state.Last.SystemPrompt = ""
	}
	return state, nil
}

func (s *Server) handleSniper(c *gin.Context) {
	user := c.GetString("user_id")
	if user == "" {
		c.AbortWithStatus(401)
		return
	}
	state, err := s.sniperState(user)
	if err != nil {
		SafeInternalError(c, "Cannot read Sniper", err)
		return
	}
	if c.Request.Method == http.MethodGet {
		c.JSON(200, state)
		return
	}
	var req struct {
		Symbols               []string `json:"symbols"`
		Previous              []string `json:"previous"`
		Interval              *int     `json:"interval"`
		PreviousInterval      *int     `json:"previousInterval"`
		RiskPercent           *float64 `json:"riskPercent"`
		PreviousRiskPercent   *float64 `json:"previousRiskPercent"`
		MinRewardRisk         *float64 `json:"minRewardRisk"`
		MaxRewardRisk         *float64 `json:"maxRewardRisk"`
		PreviousMinRewardRisk *float64 `json:"previousMinRewardRisk"`
		PreviousMaxRewardRisk *float64 `json:"previousMaxRewardRisk"`
	}
	if c.ShouldBindJSON(&req) != nil || req.Symbols == nil || req.Previous == nil {
		c.JSON(400, gin.H{"error": "Expected a watchlist and previous symbols"})
		return
	}
	if req.Interval != nil && (!store.ValidSniperInterval(*req.Interval) || req.PreviousInterval == nil) {
		c.JSON(400, gin.H{"error": "Decision interval must be a whole number between 1 and 1440 minutes"})
		return
	}
	if req.RiskPercent != nil && (!store.ValidSniperRiskPercent(*req.RiskPercent) || req.PreviousRiskPercent == nil) {
		c.JSON(400, gin.H{"error": "Risk per position must be between 0.1 and 100 percent"})
		return
	}
	symbols, err := store.SniperSymbols(req.Symbols)
	if err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}
	// Validate only additions. Delisting or a market outage must never
	// prevent removal of a symbol or clearing the entire watchlist.
	public := bybit.NewBybitTrader("", "")
	for _, symbol := range symbols {
		if !slices.Contains(state.Symbols, symbol) {
			if _, err := public.Contract(symbol); err != nil {
				c.JSON(422, gin.H{"error": "Cannot verify " + symbol + " as a trading Bybit Demo USDT perpetual. Check the symbol and retry."})
				return
			}
		}
	}
	intervalChanged := false
	store.SniperGate.Lock()
	defer func() {
		store.SniperGate.Unlock()
		if intervalChanged && s.traderManager != nil {
			if bot, err := s.traderManager.GetTrader(store.SniperID(user)); err == nil {
				bot.ReloadSniperInterval()
			}
		}
	}()
	latest, err := s.sniperState(user)
	if err != nil || !slices.Equal(latest.Symbols, req.Previous) || !slices.Equal(state.Symbols, latest.Symbols) {
		c.JSON(409, gin.H{"error": "Watchlist changed. Reload before saving."})
		return
	}
	interval := latest.Interval
	if req.Interval != nil {
		if latest.Interval != *req.PreviousInterval {
			c.JSON(409, gin.H{"error": "Decision interval changed. Reload before saving."})
			return
		}
		interval = *req.Interval
	}
	risk := latest.RiskPercent
	if req.RiskPercent != nil {
		if latest.RiskPercent != *req.PreviousRiskPercent {
			c.JSON(409, gin.H{"error": "Risk setting changed. Reload before saving."})
			return
		}
		risk = *req.RiskPercent
	}
	if !store.ValidSniperRiskPercent(risk) {
		c.JSON(400, gin.H{"error": "Invalid risk setting"})
		return
	}
	minRR, maxRR := latest.MinRewardRisk, latest.MaxRewardRisk
	if req.MinRewardRisk != nil || req.MaxRewardRisk != nil {
		if req.MinRewardRisk == nil || req.MaxRewardRisk == nil || req.PreviousMinRewardRisk == nil || req.PreviousMaxRewardRisk == nil ||
			!store.ValidSniperRewardRisk(*req.MinRewardRisk, *req.MaxRewardRisk) {
			c.JSON(400, gin.H{"error": "Reward-to-risk bounds must be positive and maximum must be at least minimum"})
			return
		}
		if minRR != *req.PreviousMinRewardRisk || maxRR != *req.PreviousMaxRewardRisk {
			c.JSON(409, gin.H{"error": "Reward-to-risk settings changed. Reload before saving."})
			return
		}
		minRR, maxRR = *req.MinRewardRisk, *req.MaxRewardRisk
	}
	if !store.ValidSniperRewardRisk(minRR, maxRR) {
		c.JSON(400, gin.H{"error": "Invalid reward-to-risk settings"})
		return
	}
	if err = s.saveSniper(user, symbols, interval, risk, minRR, maxRR); err != nil {
		c.JSON(409, gin.H{"error": err.Error()})
		return
	}
	intervalChanged = interval != latest.Interval
	next, err := s.sniperState(user)
	if err != nil {
		SafeInternalError(c, "Cannot reload Sniper", err)
		return
	}
	c.JSON(200, next)
}

func (s *Server) saveSniper(user string, symbols []string, interval int, risk, minRR, maxRR float64) error {
	id := store.SniperID(user)
	cfg := store.GetDefaultStrategyConfig("en")
	cfg.CoinSource = store.CoinSourceConfig{SourceType: "static", StaticCoins: symbols}
	cfg.RiskControl.BTCETHMaxLeverage = 20
	cfg.RiskControl.AltcoinMaxLeverage = 20
	strategy := store.Strategy{ID: id, UserID: user, Name: store.SniperName, Description: "Gemini selects candle intervals and manages Bybit Demo perpetuals."}
	if err := strategy.SetConfig(&cfg); err != nil {
		return err
	}
	err := s.store.GormDB().Transaction(func(tx *gorm.DB) error {
		var existing store.Strategy
		err := tx.Where("user_id=? AND id=?", user, id).First(&existing).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			err = tx.Create(&strategy).Error
		} else if err == nil {
			err = tx.Model(&existing).Updates(map[string]any{"config": strategy.Config, "updated_at": time.Now().UTC()}).Error
		}
		if err != nil {
			return err
		}
		var n int64
		botQuery := tx.Model(&store.Trader{}).Where("user_id=? AND id=?", user, id)
		if err = botQuery.Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return tx.Model(&store.Trader{}).Where("user_id=? AND id=?", user, id).
				Updates(map[string]any{"scan_interval_minutes": interval, "sniper_risk_percent": risk, "sniper_min_reward_risk": minRR, "sniper_max_reward_risk": maxRR}).Error
		}
		var models, accounts []string
		if err = tx.Model(&store.AIModel{}).Where("user_id=? AND enabled=? AND provider=? AND api_key<>'' AND COALESCE(custom_api_url,'')=''", user, true, "gemini").Pluck("id", &models).Error; err != nil {
			return err
		}
		if err = tx.Model(&store.Exchange{}).Where("user_id=? AND enabled=? AND exchange_type=? AND testnet=? AND api_key<>'' AND secret_key<>''", user, true, "bybit", false).Pluck("id", &accounts).Error; err != nil {
			return err
		}
		if len(models) != 1 || len(accounts) != 1 {
			return errConnections
		}
		bot := store.Trader{ID: id, StrategyID: id, UserID: user, Name: store.SniperName, AIModelID: models[0], ExchangeID: accounts[0], ScanIntervalMinutes: interval, SniperRiskPercent: risk, BTCETHLeverage: 20, AltcoinLeverage: 20}
		bot.SniperMinRewardRisk, bot.SniperMaxRewardRisk = minRR, maxRR
		if err = tx.Create(&bot).Error; err != nil {
			return err
		}
		return tx.Model(&bot).Update("show_in_competition", false).Error
	})
	if err != nil && !errors.Is(err, errConnections) {
		return errors.New("Unable to save Sniper configuration")
	}
	return err
}

var errConnections = errors.New("Enable exactly one direct Gemini connection and one Bybit Demo account in Config")
