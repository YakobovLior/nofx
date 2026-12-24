package api

import (
	"nofx/trader/types"
	"testing"
)

func TestPositionProtection(t *testing.T) {
	orders := []types.OpenOrder{
		{Side: "Sell", Type: "Stop", StopPrice: 105, ReduceOnly: true},
		{Side: "Sell", Type: "Stop", StopPrice: 97, ReduceOnly: true},
		{Side: "Buy", Type: "Stop", StopPrice: 90, ReduceOnly: true},
		{Side: "Sell", Type: "Stop", StopPrice: 110},
	}
	tp, sl := positionProtection(orders, "long", 100)
	if tp != 105 || sl != 97 {
		t.Fatalf("long TP=%v SL=%v", tp, sl)
	}
	tp, sl = positionProtection(orders, "short", 100)
	if tp != 90 || sl != 0 {
		t.Fatalf("short TP=%v SL=%v", tp, sl)
	}
}
