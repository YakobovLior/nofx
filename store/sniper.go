package store

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"sync"
)

// The private strategy and trader share a stable per-owner key. The strategy's
// static list is the only source of symbols, including after a restart.
func SniperID(user string) string { return "sniper-" + user }

const (
	SniperName                 = "Autonomous AI Sniper"
	SniperDefaultInterval      = 10
	SniperDefaultRiskPercent   = 10
	SniperDefaultMinRewardRisk = 1.5
	SniperDefaultMaxRewardRisk = 2.0
)

func ValidSniperRewardRisk(minimum, maximum float64) bool {
	return !math.IsNaN(minimum) && !math.IsInf(minimum, 0) &&
		!math.IsNaN(maximum) && !math.IsInf(maximum, 0) &&
		minimum > 0 && maximum >= minimum
}

func ValidSniperRiskPercent(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0.1 && v <= 100
}

func ValidSniperInterval(minutes int) bool {
	return minutes >= 1 && minutes <= 1440
}

// Serialize a watchlist save with the last permission check and order submission.
// Model calls and market research never hold this lock.
var SniperGate sync.Mutex
var sniperSymbol = regexp.MustCompile("^[A-Z0-9]{1,24}USDT$")

func SniperSymbols(input []string) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for _, v := range input {
		s := strings.ToUpper(strings.TrimSpace(v))
		if !strings.HasSuffix(s, "USDT") {
			s += "USDT"
		}
		if !sniperSymbol.MatchString(s) || s == "USDTUSDT" {
			return nil, fmt.Errorf("use coin tickers or USDT symbols")
		}
		if !seen[s] {
			out = append(out, s)
			seen[s] = true
		}
	}
	if len(out) > MaxCandidateCoins {
		return nil, fmt.Errorf("select up to %d coins", MaxCandidateCoins)
	}
	return out, nil
}
