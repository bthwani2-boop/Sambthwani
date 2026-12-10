# Product intent and discovery scope

The product is an independent multi-service platform, not a clone of a reference or a commerce engine forced to own all future services.

Initial domains and journeys to validate through [product discovery](https://github.com/bthwani2-boop/Sambthwani/issues/2):

| Domain | Required discovery |
| --- | --- |
| Identity | Registration, authentication, session lifecycle, recovery, roles, resource authorization and tenant isolation |
| DSH | Independent and marketplace stores, central catalog, offers, inventory, multi-store shopping, order lifecycle, pickup, delivery, dispatch, tracking, exceptions and order communication |
| WLT | Wallet funding, balanced financial records, agreements, fees, commissions, cash custody, refunds, merchant/captain dues, settlement, reconciliation and controlled withdrawals |
| Applications | Customer, merchant, captain and operator journeys; Arabic/RTL, accessible experiences, platform-specific permission and recovery flows |
| Operations | Service regions, workforce, notifications, reporting, support, observability, independent builds, recovery and release controls |

Future services must be able to reuse authorized common capabilities without owning another domain's records or requiring another wallet/identity engine. Do not create unused modules in anticipation.

The table is initial discovery scope, not final requirements or proven coverage. Use Samrim current and historical branches for ideas only, Fleetbase for functional reference, and legally suitable open-source projects for reusable implementation. Record verified requirements, traceability, unresolved decisions and acceptance tests at the owning specification. Evaluate architecture and engines in [foundation selection](https://github.com/bthwani2-boop/Sambthwani/issues/3); Go is the owner-approved preferred direction for independent backend code and TypeScript for frontends; retain suitable native engines in their own languages. Final engine, framework and version selection requires evidence.

The [founding engineering specification, revision 1.1](Sambthwani-Engineering-Specification-20261210.md) is the consolidated discovery reference. Its historical status, candidate technologies and proposed requirements do not replace the owning specifications, live Project or actual authorization.
