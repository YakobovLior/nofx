package bybit

import (
	"errors"
	"math"
	"testing"

	"github.com/shopspring/decimal"
)

func TestSniperRewardRiskBounds(t *testing.T) {
	d := decimal.RequireFromString
	c := Contract{Symbol: "TESTUSDT", MaxLeverage: 20, Tick: d("0.01"), Step: d("0.001"), MinQty: d("0.001"), MinValue: d("5"), MaxQty: d("100000")}
	for _, tc := range []struct {
		action       string
		stop, target float64
		accepted     bool
	}{
		{"open_long", 98.5, 102.25, true},
		{"open_long", 98.5, 103, true},
		{"open_long", 98.5, 101.5, false},
		{"open_long", 98.5, 103.75, false},
		{"open_short", 101.5, 97.5, true},
		{"open_short", 101.5, 99, false},
	} {
		_, err := c.entry(SniperOrder{Symbol: "TESTUSDT", Action: tc.action, Stop: tc.stop, Target: tc.target, Leverage: 5, Notional: 100}, 100, 600, 600, 1.5, 2)
		if tc.accepted && err != nil || !tc.accepted && !errors.Is(err, ErrRewardRisk) {
			t.Fatalf("%+v: unexpected error %v", tc, err)
		}
	}
}

func TestSniperRiskNotional(t *testing.T) {
	d := decimal.RequireFromString
	c := Contract{Symbol: "TESTUSDT", MaxLeverage: 20, Tick: d("0.01"), Step: d("0.001"), MinQty: d("0.001"), MinValue: d("5"), MaxQty: d("100000")}
	for _, tc := range []struct {
		name                    string
		wallet, available, stop float64
		leverage                int
		want                    float64
		fail                    bool
	}{
		{"requested example", 600, 600, 98.5, 20, 4000, false},
		{"balance falls", 450, 450, 98.5, 20, 3000, false},
		{"balance rises", 750, 750, 98.5, 20, 5000, false},
		{"wider stop", 600, 600, 97, 20, 2000, false},
		{"margin cap", 600, 100, 98.5, 5, 450, false},
		{"missing wallet", 0, 600, 98.5, 20, 0, true},
		{"invalid stop", 600, 600, 101, 20, 0, true},
		{"invalid leverage", 600, 600, 98.5, 21, 0, true},
		{"invalid balance", math.NaN(), 600, 98.5, 20, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := c.riskNotional(SniperOrder{Action: "open_long", Stop: tc.stop, Leverage: tc.leverage}, 100, tc.wallet, tc.available, 10)
			if (err != nil) != tc.fail || math.Abs(got-tc.want) > 0.00001 {
				t.Fatalf("got %v, %v; want %v, fail=%v", got, err, tc.want, tc.fail)
			}
		})
	}
	got, err := c.riskNotional(SniperOrder{Action: "open_short", Stop: 101.5, Leverage: 20}, 100, 600, 600, 10)
	if err != nil || math.Abs(got-4000) > 0.00001 {
		t.Fatalf("short: %v, %v", got, err)
	}
}

func TestSniperCustomRiskPercent(t *testing.T) {
	d := decimal.RequireFromString
	c := Contract{Symbol: "TESTUSDT", MaxLeverage: 20, Tick: d("0.01"), Step: d("0.001"), MinQty: d("0.001"), MinValue: d("5"), MaxQty: d("100000")}
	for _, tc := range []struct{ percent, want float64 }{{5, 2000}, {10, 4000}, {2.5, 1000}} {
		got, err := c.riskNotional(SniperOrder{Action: "open_long", Stop: 98.5, Leverage: 20}, 100, 600, 600, tc.percent)
		if err != nil || math.Abs(got-tc.want) > 0.00001 {
			t.Fatalf("risk %v: got %v, %v", tc.percent, got, err)
		}
	}
	for _, p := range []float64{0, -1, 101, math.NaN()} {
		if _, err := c.riskNotional(SniperOrder{Action: "open_long", Stop: 98.5, Leverage: 20}, 100, 600, 600, p); err == nil {
			t.Fatalf("accepted invalid risk %v", p)
		}
	}
}
