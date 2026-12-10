# WLT implementation

The [owning financial requirements](../../docs/finance.md) govern this service. No ledger engine, real currency, account, payment rail or monetary effect is activated.

Apply the [initial currency migration](migrations/0001_currency_policy.sql) and [decision migration](migrations/0002_currency_decisions.sql) in order as a separate migration owner. Currency definitions retain their code and atomic scale. Policy history is append-only; new versions reference an exact immutable proposal and independent affirmative review, and cannot skip a predecessor. Earlier rows remain intact without fabricated approval evidence. The resolver preserves original units and limits and derives current applicability from the latest version in one native statement only when its exact terms permit use and its activation has decision provenance. Historical rows without provenance remain readable with their original scale and limit but are never currently applicable. The current resolver requires both migrations.

Internal proposal, review and activation commands operate on pre-provisioned currency definitions. A proposal binds the expected prior version, exact policy terms and attributable decision reference. A review is independent of the proposer and cannot be overwritten. Activation is a separate effect: the proposer cannot activate, review alone changes nothing, stale proposals cannot replace the current version, and replay of a committed activation returns the original reference to the same actor. A missing review is a precondition failure, not a recorded activation outcome. Commit failure is distinguished as an unknown outcome. Native constraints and append-only triggers protect the history; a privileged migration owner remains a trusted administrative boundary.

The commands assume already verified, current and separately authorized actors. There is no Identity verifier, authenticated entry point, actual policy authority provisioning, currency definition writer, legal admission or DSH integration yet. Synthetic roles do not prove production privileges. A resolved policy is not permission to post money; protected effects must verify applicability and authority.

Use the pinned Go toolchain from this directory:

```sh
go mod download
go mod verify
go test -count=1 ./...
go vet -tags integration ./...
```

Native integration requires a fresh disposable database named `sambthwani_currency_test`. First apply migration 0001 and run `go test -tags integration -count=1 -run '^(TestPostgresCurrencyPolicy|TestReferenceValidation)$' ./internal/currency` with `WLT_TEST_ADMIN_DSN` for fixtures and `WLT_TEST_DSN` for a distinct read-only role. Keep the synthetic history, apply migration 0002, and provision separate non-elevated proposal, review and activation connections in `WLT_TEST_PROPOSE_DSN`, `WLT_TEST_REVIEW_DSN` and `WLT_TEST_ACTIVATE_DSN`. Give each command role only the applicable INSERT, SELECT and currency row-lock privileges; do not grant the reader write privileges. Run `go test -tags integration -count=1 -run '^TestCurrencyDecisions$' ./internal/currency`. Never use shared or production data. The first integration stage tests the historical schema and prepares synthetic history; the second exercises the current resolver, including exclusion of unapproved legacy history, transaction visibility, and disconnected reads. The native upgrade test depends on the original synthetic three-version history; a fresh installation is a separate migration check. Ordinary CI does not run these database tests.
