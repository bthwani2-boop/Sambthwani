// Package inventory defines the DSH owner's exact stock demand representation.
// It does not read stock availability or authorize a reservation.
package inventory

import (
	"cmp"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strings"
)

var (
	ErrPolicy    = errors.New("invalid stock measure policy")
	ErrQuantity  = errors.New("invalid stock quantity")
	ErrRange     = errors.New("quantity outside admitted range")
	ErrPrecision = errors.New("quantity is not an admitted exact increment")
	ErrDemand    = errors.New("invalid stock demand")
)

// The bounded decimal wire representation admits no fractions, exponents,
// signs, localized separators or binary floating point. Conversion is exact.
const maxDecimalBytes = 128

var decimalAmount = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)

// Scale expresses canonical quanta per input unit as an exact positive ratio.
type Scale struct {
	Numerator, Denominator int64
}

// MeasurePolicy is loaded by DSH from its canonical stock item definition,
// never supplied as conversion authority by a checkout or import client.
type MeasurePolicy struct {
	CanonicalUnit string
	Increment     int64
	Limit         int64
	Units         map[string]Scale
}

// DemandLine retains the line identity even when several lines share stock.
type DemandLine struct {
	LineID, StockID, Amount, Unit string
}

type StockLine struct {
	LineID, StockID, Unit string
	Quanta                int64
}

type StockTotal struct {
	StockID, Unit string
	Quanta        int64
}

// NormalizedDemand is a deterministic, exact intent representation. It is
// not an availability decision, operation record, or independent stock writer.
type NormalizedDemand struct {
	Lines  []StockLine
	Totals []StockTotal
}

func validID(s string) bool {
	return s != "" && strings.TrimSpace(s) == s
}

func (p MeasurePolicy) validate() error {
	if !validID(p.CanonicalUnit) || p.Increment <= 0 || p.Limit < p.Increment || len(p.Units) == 0 {
		return ErrPolicy
	}
	for unit, scale := range p.Units {
		if !validID(unit) || scale.Numerator <= 0 || scale.Denominator <= 0 {
			return ErrPolicy
		}
		if unit == p.CanonicalUnit && scale.Numerator != scale.Denominator {
			return ErrPolicy
		}
	}
	return nil
}

// quanta converts only after the owner's policy has been validated.
func (p MeasurePolicy) quanta(amount, unit string) (int64, error) {
	scale, ok := p.Units[unit]
	if !ok || len(amount) == 0 || len(amount) > maxDecimalBytes || !decimalAmount.MatchString(amount) {
		return 0, ErrQuantity
	}
	value, ok := new(big.Rat).SetString(amount)
	if !ok || value.Sign() <= 0 {
		return 0, ErrQuantity
	}
	value.Mul(value, new(big.Rat).SetFrac64(scale.Numerator, scale.Denominator))
	if !value.IsInt() {
		return 0, ErrPrecision
	}
	if !value.Num().IsInt64() {
		return 0, ErrRange
	}
	n := value.Num().Int64()
	if n > p.Limit {
		return 0, ErrRange
	}
	if n <= 0 || n%p.Increment != 0 {
		return 0, ErrPrecision
	}
	return n, nil
}

// NormalizeDemand requires owner-resolved policies keyed by physical stock
// identity in a single authorized Store. It preserves individual line
// identities and aggregates the entire demand before returning. The caller
// must still bind the result to its operation and verify current stock and
// authority inside the PostgreSQL transaction. No partial result on error.
func NormalizeDemand(lines []DemandLine, policies map[string]MeasurePolicy) (NormalizedDemand, error) {
	if len(lines) == 0 {
		return NormalizedDemand{}, ErrDemand
	}
	result := NormalizedDemand{Lines: make([]StockLine, 0, len(lines))}
	seen := make(map[string]struct{}, len(lines))
	totals := make(map[string]StockTotal)
	for _, line := range lines {
		if !validID(line.LineID) || !validID(line.StockID) {
			return NormalizedDemand{}, ErrDemand
		}
		if _, exists := seen[line.LineID]; exists {
			return NormalizedDemand{}, fmt.Errorf("%w: duplicate line", ErrDemand)
		}
		seen[line.LineID] = struct{}{}
		policy, ok := policies[line.StockID]
		if !ok {
			return NormalizedDemand{}, ErrPolicy
		}
		total, exists := totals[line.StockID]
		if !exists {
			if err := policy.validate(); err != nil {
				return NormalizedDemand{}, err
			}
			total = StockTotal{StockID: line.StockID, Unit: policy.CanonicalUnit}
		}
		n, err := policy.quanta(line.Amount, line.Unit)
		if err != nil {
			return NormalizedDemand{}, err
		}
		// Both values are positive/bounded; subtract before addition to avoid
		// overflow and enforce the owner's total admitted range.
		if n > policy.Limit-total.Quanta {
			return NormalizedDemand{}, ErrRange
		}
		total.Quanta += n
		totals[line.StockID] = total
		result.Lines = append(result.Lines, StockLine{LineID: line.LineID, StockID: line.StockID, Unit: policy.CanonicalUnit, Quanta: n})
	}
	result.Totals = make([]StockTotal, 0, len(totals))
	for _, total := range totals {
		result.Totals = append(result.Totals, total)
	}
	slices.SortFunc(result.Lines, func(a, b StockLine) int { return cmp.Compare(a.LineID, b.LineID) })
	slices.SortFunc(result.Totals, func(a, b StockTotal) int { return cmp.Compare(a.StockID, b.StockID) })
	return result, nil
}
