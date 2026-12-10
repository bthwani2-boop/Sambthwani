package inventory

import (
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

const maxInt64 int64 = 1<<63 - 1

func mass(limit, increment int64) MeasurePolicy {
	return MeasurePolicy{CanonicalUnit: "mg", Increment: increment, Limit: limit, Units: map[string]Scale{
		"mg": {1, 1}, "g": {1000, 1}, "kg": {1000000, 1}, "half-mg": {1, 2},
	}}
}

func TestNormalizeDemand(t *testing.T) {
	policies := map[string]MeasurePolicy{"rice": mass(maxInt64, 1), "oil": mass(maxInt64, 1)}
	lines := []DemandLine{{"b", "rice", "0.4", "kg"}, {"a", "rice", "300.000", "g"}, {"c", "oil", "2", "half-mg"}}
	want := NormalizedDemand{
		Lines:  []StockLine{{"a", "rice", "mg", 300000}, {"b", "rice", "mg", 400000}, {"c", "oil", "mg", 1}},
		Totals: []StockTotal{{"oil", "mg", 1}, {"rice", "mg", 700000}},
	}
	got, err := NormalizeDemand(lines, policies)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, %v; want %#v", got, err, want)
	}
	// Equivalent amounts in different admitted units and order bind the same
	// canonical demand; changing a line identity must remain observable.
	equivalent := []DemandLine{{"c", "oil", "1", "mg"}, {"a", "rice", "0.300", "kg"}, {"b", "rice", "0400000", "mg"}}
	got, err = NormalizeDemand(equivalent, policies)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("equivalence: %#v, %v", got, err)
	}
	if lines[0].LineID != "b" || lines[0].Amount != "0.4" {
		t.Fatal("input changed")
	}
}

func TestExactQuantityBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, amount, unit     string
		limit, increment, want int64
		err                    error
	}{
		{"max", "9223372036854775807", "mg", maxInt64, 1, maxInt64, nil},
		{"beyond max", "9223372036854775808", "mg", maxInt64, 1, 0, ErrRange},
		{"conversion overflow", "9223372036854775807", "kg", maxInt64, 1, 0, ErrRange},
		{"exact decimal", "0.001", "g", maxInt64, 1, 1, nil},
		{"inexact decimal", "0.0001", "g", maxInt64, 1, 0, ErrPrecision},
		{"exact ratio", "4", "half-mg", maxInt64, 1, 2, nil},
		{"inexact ratio", "1", "half-mg", maxInt64, 1, 0, ErrPrecision},
		{"increment", "2.005", "g", maxInt64, 5, 2005, nil},
		{"bad increment", "2.003", "g", maxInt64, 5, 0, ErrPrecision},
		{"limit", "101", "mg", 100, 1, 0, ErrRange},
		{"unknown unit", "1", "lb", maxInt64, 1, 0, ErrQuantity},
		{"zero", "0.000", "mg", maxInt64, 1, 0, ErrQuantity},
		{"negative", "-1", "mg", maxInt64, 1, 0, ErrQuantity},
		{"signed", "+1", "mg", maxInt64, 1, 0, ErrQuantity},
		{"fraction", "1/2", "g", maxInt64, 1, 0, ErrQuantity},
		{"exponent", "1e3", "mg", maxInt64, 1, 0, ErrQuantity},
		{"space", " 1", "mg", maxInt64, 1, 0, ErrQuantity},
		{"comma", "1,000", "mg", maxInt64, 1, 0, ErrQuantity},
		{"nonascii", "١", "mg", maxInt64, 1, 0, ErrQuantity},
		{"hex", "0x10", "mg", maxInt64, 1, 0, ErrQuantity},
		{"empty", "", "mg", maxInt64, 1, 0, ErrQuantity},
		{"trailing point", "1.", "mg", maxInt64, 1, 0, ErrQuantity},
		{"leading point", ".1", "mg", maxInt64, 1, 0, ErrQuantity},
		{"bounded input", strings.Repeat("0", 129), "mg", maxInt64, 1, 0, ErrQuantity},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NormalizeDemand([]DemandLine{{"line", "stock", tc.amount, tc.unit}}, map[string]MeasurePolicy{"stock": mass(tc.limit, tc.increment)})
			if !errors.Is(err, tc.err) {
				t.Fatalf("error %v, want %v", err, tc.err)
			}
			if tc.err != nil {
				if !reflect.DeepEqual(got, NormalizedDemand{}) {
					t.Fatalf("partial demand: %#v", got)
				}
			} else if len(got.Totals) != 1 || got.Totals[0].Quanta != tc.want {
				t.Fatalf("got %#v, want %d", got, tc.want)
			}
		})
	}
}

func TestRejectEntireDemand(t *testing.T) {
	for _, tc := range []struct {
		name     string
		lines    []DemandLine
		policies map[string]MeasurePolicy
		err      error
	}{
		{"empty", nil, nil, ErrDemand},
		{"duplicate line", []DemandLine{{"l", "x", "1", "mg"}, {"l", "y", "1", "mg"}}, map[string]MeasurePolicy{"x": mass(1000, 1), "y": mass(1000, 1)}, ErrDemand},
		{"missing identity", []DemandLine{{"", "x", "1", "mg"}}, map[string]MeasurePolicy{"x": mass(1000, 1)}, ErrDemand},
		{"missing stock policy", []DemandLine{{"l", "x", "1", "mg"}}, nil, ErrPolicy},
		{"bad policy ratio", []DemandLine{{"l", "x", "1", "mg"}}, map[string]MeasurePolicy{"x": {CanonicalUnit: "mg", Increment: 1, Limit: 1000, Units: map[string]Scale{"mg": {1, 0}}}}, ErrPolicy},
		{"bad canonical ratio", []DemandLine{{"l", "x", "1", "mg"}}, map[string]MeasurePolicy{"x": {CanonicalUnit: "mg", Increment: 1, Limit: 1000, Units: map[string]Scale{"mg": {2, 1}}}}, ErrPolicy},
		{"zero increment", []DemandLine{{"l", "x", "1", "mg"}}, map[string]MeasurePolicy{"x": mass(1000, 0)}, ErrPolicy},
		{"aggregate range", []DemandLine{{"a", "x", "700", "mg"}, {"b", "x", "700", "mg"}}, map[string]MeasurePolicy{"x": mass(1000, 1)}, ErrRange},
		{"aggregate overflow", []DemandLine{{"a", "x", "9223372036854775807", "mg"}, {"b", "x", "1", "mg"}}, map[string]MeasurePolicy{"x": mass(maxInt64, 1)}, ErrRange},
		{"second stock invalid", []DemandLine{{"a", "x", "1", "mg"}, {"b", "y", "-1", "mg"}}, map[string]MeasurePolicy{"x": mass(1000, 1), "y": mass(1000, 1)}, ErrQuantity},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NormalizeDemand(tc.lines, tc.policies)
			if !errors.Is(err, tc.err) || !reflect.DeepEqual(got, NormalizedDemand{}) {
				t.Fatalf("got %#v, %v; want no result and %v", got, err, tc.err)
			}
		})
	}
}

func FuzzCanonicalQuanta(f *testing.F) {
	f.Add(uint64(1))
	f.Add(uint64(maxInt64))
	f.Add(uint64(maxInt64) + 1)
	f.Add(uint64(0))
	f.Fuzz(func(t *testing.T, n uint64) {
		got, err := NormalizeDemand([]DemandLine{{"l", "s", strconv.FormatUint(n, 10), "mg"}}, map[string]MeasurePolicy{"s": mass(maxInt64, 1)})
		if n == 0 || n > uint64(maxInt64) {
			if err == nil {
				t.Fatal("accepted outside range")
			}
			return
		}
		if err != nil || len(got.Totals) != 1 || got.Totals[0].Quanta != int64(n) {
			t.Fatalf("quantity %d: %#v %v", n, got, err)
		}
	})
}
