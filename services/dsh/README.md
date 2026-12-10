# DSH implementation

The [owning requirements](../../docs/commerce.md) and its inventory persistence design govern this service.

The first internal inventory component normalizes requested measured quantities to exact canonical quanta and aggregates demand by physical stock identity. It uses the Go standard library. Measure policies must be resolved from authoritative DSH records in the authorized Store; the input amount uses a bounded ASCII decimal representation (128 bytes), and unit ratios and admitted increments are exact. Equivalent quantity representations yield the same canonical line and stock totals; the line identity is preserved. There is no floating-point conversion or implicit rounding. Errors return no partial demand.

This is an input-domain foundation, not an inventory reservation or authorization API. The PostgreSQL owner transaction must still validate current stock, policy version, authority, durable outcomes and all affected records. No database schema, external endpoint, runtime deployment or complete inventory owner is implemented by this increment.

From this directory, run the pinned Go toolchain:

```sh
go test -count=1 ./...
go vet ./...
```
