# DSH implementation

The [owning requirements](../../docs/commerce.md) and its inventory persistence design govern this service.

The internal inventory component normalizes requested measured quantities to exact canonical quanta and aggregates demand by physical stock identity. Measure policies come from authoritative DSH records in the authorized Store. The bounded ASCII decimal representation (128 bytes), unit ratios and admitted increments are exact. Equivalent representations yield the same canonical line and stock totals, preserving line identity; errors return no partial demand.

Apply the [initial migration](migrations/0001_inventory.sql), [lifecycle migration](migrations/0002_inventory_lifecycle.sql) and [catalogue draft migration](migrations/0003_catalogue_drafts.sql) in order, once as a separate DSH migration owner. The migrations retain existing Store, operation and reservation history. All current internal inventory writers share native PostgreSQL locking, local Store authority, operation identity and effect persistence. The implemented operations are reserve, receipt, physical count correction, partial or full hold release and consumption, and relocation of the full remaining hold. Corrections bind the observed stock revision and an evidence reference. Transition amounts use owner-resolved canonical quanta; no client conversion authority or physical movement is inferred from reservation relocation.

Store draft creation is an internal command bound to the verified Merchant actor and stable creation operation. Its current immutable draft name and initial relation bind the retry; future metadata changes must retain original creation intent. Current Store ownership is checked through one common Store transaction boundary, also used by inventory. The catalogue migration defines shared/private Product and Variant identities and Store-scoped draft Offers referencing existing inventory items, without publication or sale price. Catalogue admission and mutation are not yet exposed; relational tests use explicit fixtures.

This is not an exposed API. Identity verification, delegated and customer checkout authority, Store admission, catalogue writers, pricing, item admission and policy changes, verified receiving/counting evidence, physical stock transfer, independent recovery, deployment grants and integrated journey acceptance remain unimplemented. Synthetic fixtures are not product admission or authorization. No production image is accepted. Do not expose the internal operations or grant application clients database credentials.

From this directory, run the pinned Go toolchain:

```sh
go mod download
go mod verify
go test -count=1 ./...
go vet -tags integration ./...
```

The native PostgreSQL integration suite is explicitly invoked with `go test -tags integration -count=1 ./internal/inventory`. It requires a fresh, disposable database named `sambthwani_inventory_test` with all three migrations applied, plus separately provisioned migration/test-fixture and restricted DSH runtime connections in `DSH_TEST_ADMIN_DSN` and `DSH_TEST_DSN`. Never point it at shared or production data. The suite fails if the environment is absent or contains Store data. Ordinary CI runs unit tests; integration acceptance requires the actual isolated database run.
