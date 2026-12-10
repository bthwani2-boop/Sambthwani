// Package currency resolves WLT's canonical currency definitions and
// versioned applicability and policy decisions. It has no financial ledger.
package currency

import (
	"context"
	"errors"
	"regexp"

	"github.com/jackc/pgx/v5"
)

var (
	ErrInput       = errors.New("invalid currency policy reference")
	ErrUnavailable = errors.New("currency policy reference unavailable")
)

var codePattern = regexp.MustCompile(`^[A-Z]{3}$`)
var idPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type Reference struct {
	Code, PolicyID string
	Version        int64
}

func (r Reference) valid() bool {
	return codePattern.MatchString(r.Code) && idPattern.MatchString(r.PolicyID) && r.Version > 0
}

// Admission is the owner's answer for the requested exact policy version,
// not a permission token or a guarantee that a later effect is authorized.
type Admission struct {
	Reference
	Scale    int16
	MaxMinor int64
	Admitted bool
}

// Resolve reads one native statement snapshot. A historical version keeps
// its unit definition and limit, but only the latest approved and activated version is
// currently applicable when its terms permit use. Legacy history without activation provenance is never applicable. A missing/mismatched reference is unavailable,
// not an invented denial snapshot. Database errors remain unresolved.
// The future protected entry point must authorize callers and authenticate
// the transport; this function is internal and uses the WLT read role.
func Resolve(ctx context.Context, conn *pgx.Conn, ref Reference) (Admission, error) {
	if !ref.valid() {
		return Admission{}, ErrInput
	}
	result := Admission{Reference: ref}
	err := conn.QueryRow(ctx, `SELECT c.atomic_scale,p.max_minor,
		p.proposal_id IS NOT NULL AND p.admitted AND NOT EXISTS (
			SELECT 1 FROM wlt.currency_policy newer
			WHERE newer.currency_id=p.currency_id AND newer.version>p.version
		)
		FROM wlt.currency c JOIN wlt.currency_policy p ON p.currency_id=c.id
		WHERE c.id=$1 AND c.code=$2 AND p.version=$3`, ref.PolicyID, ref.Code, ref.Version).
		Scan(&result.Scale, &result.MaxMinor, &result.Admitted)
	if errors.Is(err, pgx.ErrNoRows) {
		return Admission{}, ErrUnavailable
	}
	if err != nil {
		return Admission{}, err
	}
	return result, nil
}
