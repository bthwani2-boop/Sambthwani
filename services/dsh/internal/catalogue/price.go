package catalogue

import (
	"context"
	"errors"
	"math"
	"math/big"
	"regexp"

	"github.com/bthwani2-boop/Sambthwani/services/dsh/internal/store"
	"github.com/jackc/pgx/v5"
)

var (
	ErrCurrencyUnresolved = errors.New("verified currency policy unavailable")
	ErrInexactSubtotal    = errors.New("subtotal is not an exact currency unit")
	ErrSubtotalRange      = errors.New("subtotal exceeds admitted range")
)

var currencyCode = regexp.MustCompile(`^[A-Z]{3}$`)

// PriceIntent binds exact atomic currency units and canonical stock quanta.
// No price is represented by absence of a revision; zero is a valid amount.
type PriceIntent struct {
	OfferID                     string
	ExpectedRevision            int64
	Currency, CurrencyPolicyID  string
	CurrencyPolicyVersion       int64
	AmountMinor                 int64
	CanonicalUnit               string
	MeasureVersion, BasisQuanta int64
}

// CurrencyAdmission is a snapshot resolved through the future WLT owner
// boundary. Never decode it from a merchant request or treat its fields as
// proof of origin. A nil or mismatched snapshot is unresolved, not rejection.
// This internal draft-only increment has no live resolver or sale endpoint.
type CurrencyAdmission struct {
	Code, PolicyID string
	Version        int64
	Scale          int16
	MaxMinor       int64
	Admitted       bool
}

func rejectPrice(reason string) Result { return Result{Outcome: "rejected", Reason: reason} }

// SetDraftPrice appends a revision, using the same catalogue transaction and
// outcome mechanism as other catalogue commands. The exact retry reads its
// original result before re-evaluating currency or measure policy.
func SetDraftPrice(ctx context.Context, conn *pgx.Conn, storeID, actor, op string, i PriceIntent, admission *CurrencyAdmission) (Result, error) {
	if !store.ValidID(i.OfferID) || !store.ValidID(i.CurrencyPolicyID) || !currencyCode.MatchString(i.Currency) ||
		i.ExpectedRevision < 0 || i.ExpectedRevision == math.MaxInt64 || i.CurrencyPolicyVersion <= 0 || i.AmountMinor < 0 ||
		!textValid(i.CanonicalUnit, 128) || i.MeasureVersion <= 0 || i.BasisQuanta <= 0 {
		return Result{}, ErrInput
	}
	return execute(ctx, conn, storeID, actor, op, "set_draft_price", i, func(tx pgx.Tx) (Result, error) {
		if admission == nil || admission.Code != i.Currency || admission.PolicyID != i.CurrencyPolicyID || admission.Version != i.CurrencyPolicyVersion ||
			admission.Scale < 0 || admission.Scale > 18 || admission.MaxMinor <= 0 {
			return Result{}, ErrCurrencyUnresolved
		}
		if !admission.Admitted {
			return rejectPrice("currency_unavailable"), nil
		}
		if i.AmountMinor > admission.MaxMinor {
			return rejectPrice("amount_limit"), nil
		}
		var mode string
		var item *string
		err := tx.QueryRow(ctx, "SELECT stock_mode,inventory_item_id::text FROM dsh.offer WHERE store_id=$1 AND id=$2", storeID, i.OfferID).Scan(&mode, &item)
		if errors.Is(err, pgx.ErrNoRows) {
			return unavailable(), nil
		}
		if err != nil {
			return Result{}, err
		}
		if mode != "finite" || item == nil {
			return rejectPrice("incompatible_measure"), nil
		}
		var unit string
		var increment, limit, version int64
		err = tx.QueryRow(ctx, "SELECT canonical_unit,increment,quantity_limit,policy_version FROM dsh.inventory_item WHERE store_id=$1 AND id=$2", storeID, *item).Scan(&unit, &increment, &limit, &version)
		if err != nil {
			return Result{}, err
		}
		if unit != i.CanonicalUnit || version != i.MeasureVersion || i.BasisQuanta > limit || i.BasisQuanta%increment != 0 {
			return rejectPrice("incompatible_measure"), nil
		}
		var current int64
		err = tx.QueryRow(ctx, "SELECT coalesce(max(revision),0) FROM dsh.offer_price WHERE store_id=$1 AND offer_id=$2", storeID, i.OfferID).Scan(&current)
		if err != nil {
			return Result{}, err
		}
		if current != i.ExpectedRevision {
			return rejectPrice("stale_price"), nil
		}
		_, err = tx.Exec(ctx, `INSERT INTO dsh.offer_price(store_id,offer_id,revision,operation_id,currency,currency_policy_id,currency_policy_version,currency_scale,amount_minor,item_id,canonical_unit,measure_version,basis_quanta)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`, storeID, i.OfferID, current+1, op, i.Currency, i.CurrencyPolicyID, i.CurrencyPolicyVersion, admission.Scale, i.AmountMinor, *item, unit, version, i.BasisQuanta)
		if err != nil {
			return Result{}, err
		}
		return committed(), nil
	})
}

// ExactSubtotal computes a merchandise subtotal only. The caller must
// resolve the same currency/measure version, authorized price, quantity and
// currency limit. No rounding policy, fee, balance or payable is inferred.
// A wide intermediate avoids rejecting a representable final amount.
func ExactSubtotal(amountMinor, basisQuanta, quantityQuanta, maxMinor int64) (int64, error) {
	if amountMinor < 0 || basisQuanta <= 0 || quantityQuanta <= 0 || maxMinor <= 0 {
		return 0, ErrInput
	}
	if amountMinor > maxMinor {
		return 0, ErrSubtotalRange
	}
	product := new(big.Int).Mul(big.NewInt(amountMinor), big.NewInt(quantityQuanta))
	quotient, remainder := new(big.Int), new(big.Int)
	quotient.QuoRem(product, big.NewInt(basisQuanta), remainder)
	if remainder.Sign() != 0 {
		return 0, ErrInexactSubtotal
	}
	if !quotient.IsInt64() || quotient.Int64() > maxMinor {
		return 0, ErrSubtotalRange
	}
	return quotient.Int64(), nil
}
