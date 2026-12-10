# WLT implementation

The [owning financial requirements](../../docs/finance.md) govern this service. This increment does not adopt a ledger engine or activate currency, financial accounts, payment rails, or money.

The [initial currency migration](migrations/0001_currency_policy.sql) defines stable currency identity, code, atomic scale, and successive policy versions with exact positive limits, applicability and attributable decision references. No initial currency is seeded. A definition is immutable within its identity; a different atomic unit cannot silently change prior amounts. A version chain must start at one and cannot skip predecessors. Only a separately authorized provisioning owner may write policy history; authoring, review and activation are not implemented. A read role receives no write privileges.

The internal currency resolver reads the requested exact version and derives current applicability from the same history in one PostgreSQL statement. A superseded version preserves its original units and limit but is no longer currently admitted. An unknown reference or interrupted read returns no admission snapshot. No remote API, authentication, cross-owner currency consumer or authorization to post money is provided. The future owning contract must authenticate and authorize current readers and revalidate applicability at each protected effect.

Use the pinned Go toolchain from this directory:

```sh
go mod download
go mod verify
go test -count=1 ./...
go vet -tags integration ./...
```

The native PostgreSQL integration test requires a fresh, disposable database named `sambthwani_currency_test` with the initial migration applied. Set `WLT_TEST_ADMIN_DSN` for synthetic fixtures and `WLT_TEST_DSN` for a separately provisioned non-superuser read-only WLT role. Run `go test -tags integration -count=1 ./internal/currency`. Never use shared or production data. The suite requires empty currency tables and does not activate actual currency or grant production authority.
