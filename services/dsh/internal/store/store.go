// Package store owns DSH Store draft creation and current local ownership.
package store

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

var (
	ErrInput          = errors.New("invalid Store intent")
	ErrAuthority      = errors.New("Store operation not authorized")
	ErrConflict       = errors.New("Store creation identity conflicts")
	ErrOutcomeUnknown = errors.New("Store creation outcome unknown")
)

var uuid = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func ValidID(s string) bool { return uuid.MatchString(s) }

func rollback(tx pgx.Tx) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = tx.Rollback(ctx)
}

// BeginOwner is the common current local Store ownership boundary. The
// caller must obtain actor from verified Identity, not client-supplied data.
func BeginOwner(ctx context.Context, conn *pgx.Conn, id, actor string) (pgx.Tx, error) {
	return beginOwner(ctx, conn, id, actor, false)
}

// BeginExclusiveOwner serializes catalogue mutations in one Store without
// upgrading a shared lock. Inventory uses the same authority check.
func BeginExclusiveOwner(ctx context.Context, conn *pgx.Conn, id, actor string) (pgx.Tx, error) {
	return beginOwner(ctx, conn, id, actor, true)
}

func beginOwner(ctx context.Context, conn *pgx.Conn, id, actor string, exclusive bool) (pgx.Tx, error) {
	if !ValidID(id) || !ValidID(actor) {
		return nil, ErrInput
	}
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return nil, err
	}
	var owner string
	query := "SELECT owner_person_id::text FROM dsh.store WHERE id=$1 FOR SHARE"
	if exclusive {
		query = "SELECT owner_person_id::text FROM dsh.store WHERE id=$1 FOR NO KEY UPDATE"
	}
	err = tx.QueryRow(ctx, query, id).Scan(&owner)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && owner != actor) {
		err = ErrAuthority
	}
	if err != nil {
		rollback(tx)
		return nil, err
	}
	return tx, nil
}

type DraftIntent struct {
	StoreID, OperationID, Name, Relation string
}

// CreateDraft is an internal owner operation, not an admission endpoint.
// verifiedMerchant must be obtained from a verified current Merchant role.
// No role verifier or external API is admitted yet. The created identity
// has no publication, opening hours, stock, agreement or sale capability.
func CreateDraft(ctx context.Context, conn *pgx.Conn, verifiedMerchant string, i DraftIntent) (string, error) {
	if !ValidID(verifiedMerchant) || !ValidID(i.StoreID) || !ValidID(i.OperationID) ||
		!utf8.ValidString(i.Name) || strings.IndexByte(i.Name, 0) >= 0 {
		return "", ErrInput
	}
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return "", err
	}
	defer rollback(tx)
	var outcome string
	err = tx.QueryRow(ctx, "SELECT dsh.create_store_draft($1,$2,$3,$4,$5)",
		i.StoreID, verifiedMerchant, i.OperationID, i.Name, i.Relation).Scan(&outcome)
	if err != nil {
		return "", err
	}
	switch outcome {
	case "invalid":
		return "", ErrInput
	case "conflict":
		return "", ErrConflict
	case "authority":
		return "", ErrAuthority
	case "replayed":
		return i.StoreID, nil
	case "created":
		if err = tx.Commit(ctx); err != nil {
			return "", fmt.Errorf("%w: %w", ErrOutcomeUnknown, err)
		}
		return i.StoreID, nil
	default:
		return "", errors.New("invalid native Store admission result")
	}
}
