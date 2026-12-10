# DSH implementation

The [owning requirements](../../docs/commerce.md) and its inventory persistence design govern this service.

The internal inventory component normalizes requested measured quantities to exact canonical quanta and aggregates demand by physical stock identity. Measure policies come from authoritative DSH records in the authorized Store. The bounded ASCII decimal representation (128 bytes), unit ratios and admitted increments are exact. Equivalent representations yield the same canonical line and stock totals, preserving line identity; errors return no partial demand.

The [initial migration](migrations/0001_inventory.sql) defines Store, physical items and their exact measurement policies, locations, stock, operation outcomes, reservations and stock effects. Run it once as a separate DSH migration owner in a fresh admitted database. The internal reservation transaction uses pgx, ordered stock locks and native constraints. It checks local Store ownership, loads authoritative measures, persists definitive business rejection or committed reservation and effects atomically, and reads the existing result for an exact replay.

This is not an exposed API. Identity verification, delegated and customer checkout authority, Store/item admission and policy changes, physical receipt, release/consume/relocation, independent recovery, deployment grants and integrated acceptance remain unimplemented. Synthetic fixtures are not product admission or authorization. No production image is accepted. Do not expose the internal operation or grant application clients database credentials.

From this directory, run the pinned Go toolchain:

```sh
go test -count=1 ./...
go vet ./...
```

The native PostgreSQL integration suite is explicitly invoked with `go test -tags integration -count=1 ./internal/inventory`. It requires a fresh, disposable database named `sambthwani_inventory_test` with the initial migration already applied, plus separately provisioned migration/test-fixture and restricted DSH runtime connections in `DSH_TEST_ADMIN_DSN` and `DSH_TEST_DSN`. Never point it at shared or production data. The suite fails if the environment is absent or contains Store data. Ordinary CI runs unit tests; integration acceptance requires the actual isolated database run.
