# WLT implementation

The [owning financial requirements](../../docs/finance.md) govern this service. No ledger engine, real currency, account, payment rail or monetary effect is activated.

Apply the [initial migration](migrations/0001_currency_policy.sql), [decision migration](migrations/0002_currency_decisions.sql) and [admission migration](migrations/0003_currency_admission.sql) in order under the same trusted migration owner. The last migration validates retained decision evidence and predecessor history before admitting the native command boundary. Incompatible history blocks migration atomically; no fabricated approvals or rewritten evidence. Historical rows without decision provenance retain their original units and limits, but are not currently applicable.

Provision distinct non-elevated runtime roles with schema usage and execution rights only: reader for resolve, proposer for propose and proposal readback, reviewer for review and review readback, activator for activate and activation readback. Remove superseded direct table and column-level grants, including row-lock privileges. The native owner validates evidence, serializes decisions and preserves original committed outcomes. Go handles transport and transaction outcomes; use the original identity for authorized readback after an uncertain commit.

The commands require already verified, current and separately authorized actors. Identity verification, authenticated entry points, actual policy authority provisioning, currency definition writing, legal admission and DSH integration remain unimplemented. Synthetic role checks do not prove production privileges.

Use the pinned Go toolchain from this directory:

```sh
go mod download
go mod verify
go test -count=1 ./...
go vet -tags integration,recovery ./...
```

The reproducible integration command from the repository root is `bash scripts/test-postgres.sh wlt`. It uses the selected Docker context and a digest-pinned disposable PostgreSQL image. The runner exercises the populated upgrade, incompatible history rejection, fresh installation, retired-grant denial, native decision concurrency and readback, then restores schema, grants and complete rows to an independent database process and verifies recovered behavior. On Windows with Git Bash and an SSH Docker context, use the authorized native Windows OpenSSH client on PATH. Never use an existing database or expose test ports. This runner is not production provisioning or acceptance.
