package trader

import (
	"errors"
	"testing"
)

func TestSniperFailureReason(t *testing.T) {
	for _, tc := range []struct{ err, want string }{
		{"required margin exceeds available demo budget", "Insufficient available margin"},
		{"Bybit rejected order (code 110007): ab not enough for new order", "Insufficient available margin"},
		{"Bybit rejected order (code 10001): invalid parameter", "Bybit rejected the order"},
		{"permission withdrawn", ""},
		{"connection timeout", "Order attempt failed; check NOFX logs and Bybit Demo for status"},
	} {
		if got := sniperFailureReason(errors.New(tc.err)); got != tc.want {
			t.Errorf("%q: %q", tc.err, got)
		}
	}
}
