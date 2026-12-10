package catalogue

import (
	"errors"
	"math"
	"testing"
)

func TestExactSubtotal(t *testing.T) {
	for _, c := range []struct {
		name                            string
		amount, basis, qty, limit, want int64
		err                             error
	}{
		{"zero", 0, 1000, 333, 1000, 0, nil},
		{"measured", 1500, 1000, 700, 10000, 1050, nil},
		{"inexact", 1, 3, 1, 100, 0, ErrInexactSubtotal},
		{"wide intermediate", math.MaxInt64, math.MaxInt64, math.MaxInt64, math.MaxInt64, math.MaxInt64, nil},
		{"overflow", math.MaxInt64, 1, 2, math.MaxInt64, 0, ErrSubtotalRange},
		{"over limit", 100, 1, 2, 150, 0, ErrSubtotalRange},
		{"unit price over limit", 200, 2, 1, 150, 0, ErrSubtotalRange},
		{"negative", -1, 1, 1, 1, 0, ErrInput},
		{"no basis", 1, 0, 1, 1, 0, ErrInput},
		{"no quantity", 1, 1, 0, 1, 0, ErrInput},
		{"no limit", 1, 1, 1, 0, 0, ErrInput},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := ExactSubtotal(c.amount, c.basis, c.qty, c.limit)
			if got != c.want || !errors.Is(err, c.err) {
				t.Fatalf("got %d %v; want %d %v", got, err, c.want, c.err)
			}
		})
	}
}
