package currency

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

var (
	ErrConflict       = errors.New("currency operation identity conflicts")
	ErrAuthority      = errors.New("currency decision authority denied")
	ErrStale          = errors.New("currency policy version is stale")
	ErrReview         = errors.New("approved currency review required")
	ErrOutcomeUnknown = errors.New("currency operation outcome unknown")
)

type Proposal struct {
	ID, CurrencyID            string
	ExpectedVersion, MaxMinor int64
	Admitted                  bool
	DecisionReference         string
}

type Review struct {
	ID, ProposalID string
	Approved       bool
	Evidence       string
}

func rollback(tx pgx.Tx) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = tx.Rollback(ctx)
}

func commit(ctx context.Context, tx pgx.Tx) error {
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("%w: %w", ErrOutcomeUnknown, err)
	}
	return nil
}

func decisionResult(outcome string) error {
	switch outcome {
	case "committed", "replayed":
		return nil
	case "invalid":
		return ErrInput
	case "unavailable":
		return ErrUnavailable
	case "conflict":
		return ErrConflict
	case "authority":
		return ErrAuthority
	case "stale":
		return ErrStale
	case "review":
		return ErrReview
	default:
		return fmt.Errorf("unexpected native currency decision outcome %q", outcome)
	}
}

// Native commands own validation, serialization, admission and replay.
// Keep an explicit transaction: statement errors are not business outcomes,
// and a failed commit is not evidence of rejection.
func executeDecision(ctx context.Context, conn *pgx.Conn, run func(pgx.Tx) (string, error)) error {
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return err
	}
	defer rollback(tx)
	outcome, err := run(tx)
	if err != nil {
		return err
	}
	if err = decisionResult(outcome); err != nil {
		return err
	}
	if outcome == "committed" {
		return commit(ctx, tx)
	}
	return nil
}

// Text encoding is an input transport constraint; the native owner validates
// evidence contents, bounds and all business terms.
func textEncodable(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

// Propose, ReviewProposal and Activate are internal owner operations.
// The caller must verify current distinct privileges with Identity before
// invoking them. No production entry point or currency provisioning is
// admitted. Actor arguments do not themselves grant authority.
func Propose(ctx context.Context, conn *pgx.Conn, actor string, p Proposal) error {
	if !idPattern.MatchString(actor) || !idPattern.MatchString(p.ID) || !idPattern.MatchString(p.CurrencyID) || !textEncodable(p.DecisionReference) {
		return ErrInput
	}
	return executeDecision(ctx, conn, func(tx pgx.Tx) (string, error) {
		var outcome string
		err := tx.QueryRow(ctx, "SELECT wlt.propose_currency($1,$2,$3,$4,$5,$6,$7)",
			actor, p.ID, p.CurrencyID, p.ExpectedVersion, p.MaxMinor, p.Admitted, p.DecisionReference).Scan(&outcome)
		return outcome, err
	})
}

func ReviewProposal(ctx context.Context, conn *pgx.Conn, actor string, r Review) error {
	if !idPattern.MatchString(actor) || !idPattern.MatchString(r.ID) || !idPattern.MatchString(r.ProposalID) || !textEncodable(r.Evidence) {
		return ErrInput
	}
	return executeDecision(ctx, conn, func(tx pgx.Tx) (string, error) {
		var outcome string
		err := tx.QueryRow(ctx, "SELECT wlt.review_currency($1,$2,$3,$4,$5)",
			actor, r.ID, r.ProposalID, r.Approved, r.Evidence).Scan(&outcome)
		return outcome, err
	})
}

// Activate uses the immutable proposal identity as the activation identity.
// Read the exact original result in the same transaction after admission.
func Activate(ctx context.Context, conn *pgx.Conn, actor, proposalID string) (Reference, error) {
	if !idPattern.MatchString(actor) || !idPattern.MatchString(proposalID) {
		return Reference{}, ErrInput
	}
	var ref Reference
	err := executeDecision(ctx, conn, func(tx pgx.Tx) (string, error) {
		var outcome string
		if err := tx.QueryRow(ctx, "SELECT wlt.activate_currency($1,$2)", actor, proposalID).Scan(&outcome); err != nil {
			return "", err
		}
		if outcome == "committed" || outcome == "replayed" {
			var err error
			ref, err = readActivation(ctx, tx, actor, proposalID)
			if errors.Is(err, ErrUnavailable) {
				return "", errors.New("native activation missing original result")
			}
			if err != nil {
				return "", err
			}
		}
		return outcome, nil
	})
	if err != nil {
		return Reference{}, err
	}
	return ref, nil
}

func readbackError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrUnavailable
	}
	return err
}

// ReadProposal and ReadReview recover the original admitted records without
// writing or re-evaluating their business decision. The caller must separately
// verify current permission to disclose; missing and other-actor records are
// indistinguishable. These methods are not a substitute for Identity.
func ReadProposal(ctx context.Context, conn *pgx.Conn, actor, id string) (Proposal, error) {
	if !idPattern.MatchString(actor) || !idPattern.MatchString(id) {
		return Proposal{}, ErrInput
	}
	var p Proposal
	err := conn.QueryRow(ctx, "SELECT id::text,currency_id::text,expected_version,max_minor,admitted,decision_reference FROM wlt.read_currency_proposal($1,$2)",
		actor, id).Scan(&p.ID, &p.CurrencyID, &p.ExpectedVersion, &p.MaxMinor, &p.Admitted, &p.DecisionReference)
	if err != nil {
		return Proposal{}, readbackError(err)
	}
	return p, nil
}

func ReadReview(ctx context.Context, conn *pgx.Conn, actor, id string) (Review, error) {
	if !idPattern.MatchString(actor) || !idPattern.MatchString(id) {
		return Review{}, ErrInput
	}
	var r Review
	err := conn.QueryRow(ctx, "SELECT id::text,proposal_id::text,approved,evidence FROM wlt.read_currency_review($1,$2)",
		actor, id).Scan(&r.ID, &r.ProposalID, &r.Approved, &r.Evidence)
	if err != nil {
		return Review{}, readbackError(err)
	}
	return r, nil
}

type queryer interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func readActivation(ctx context.Context, conn queryer, actor, proposalID string) (Reference, error) {
	var ref Reference
	err := conn.QueryRow(ctx, "SELECT code,currency_id::text,version FROM wlt.read_currency_activation($1,$2)",
		actor, proposalID).Scan(&ref.Code, &ref.PolicyID, &ref.Version)
	if err != nil {
		return Reference{}, readbackError(err)
	}
	return ref, nil
}

// ReadActivation reconciles the original effect without activating a
// proposal. A historical activation remains readable to its authorized
// original actor even after a successor policy changes applicability.
func ReadActivation(ctx context.Context, conn *pgx.Conn, actor, proposalID string) (Reference, error) {
	if !idPattern.MatchString(actor) || !idPattern.MatchString(proposalID) {
		return Reference{}, ErrInput
	}
	return readActivation(ctx, conn, actor, proposalID)
}
