// Package store owns DSH Store draft creation and current local ownership.
package store

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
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

func validName(s string) bool {
	return len(s) > 0 && len(s) <= 256 && utf8.ValidString(s) && strings.TrimSpace(s) == s && strings.IndexFunc(s, unicode.IsControl) < 0
}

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
	if !ValidID(verifiedMerchant) || !ValidID(i.StoreID) || !ValidID(i.OperationID) || !validName(i.Name) || (i.Relation != "DIRECT" && i.Relation != "MARKETPLACE") {
		return "", ErrInput
	}
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return "", err
	}
	defer rollback(tx)
	tag, err := tx.Exec(ctx, `INSERT INTO dsh.store(id,owner_person_id,relation,display_name,creation_operation_id,creation_actor_id,creation_relation)
		VALUES($1,$2,$3,$4,$5,$2,$3) ON CONFLICT DO NOTHING`, i.StoreID, verifiedMerchant, i.Relation, i.Name, i.OperationID)
	if err != nil {
		return "", err
	}
	if tag.RowsAffected() == 0 {
		// Lookup only by this actor's original identity; unrelated Store
		// IDs disclose no row or owner details. No second effect on replay.
		var id, owner, name, relation string
		err = tx.QueryRow(ctx, `SELECT id::text,owner_person_id::text,display_name,creation_relation
			FROM dsh.store WHERE creation_actor_id=$1 AND creation_operation_id=$2 FOR SHARE`, verifiedMerchant, i.OperationID).Scan(&id, &owner, &name, &relation)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrConflict
		}
		if err != nil {
			return "", err
		}
		if owner != verifiedMerchant {
			return "", ErrAuthority
		}
		if id != i.StoreID || name != i.Name || relation != i.Relation {
			return "", ErrConflict
		}
		return id, nil
	}
	if err = tx.Commit(ctx); err != nil {
		return "", fmt.Errorf("%w: %w", ErrOutcomeUnknown, err)
	}
	return i.StoreID, nil
}
