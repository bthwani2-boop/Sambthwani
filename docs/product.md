# Product intent and requirements

Sambthwani is an independent multi-service platform. Commerce and delivery are its first business service; future services have independent business lifecycles and may reuse authorized identity and financial capabilities without being forced into a Store, cart or commerce order.

## Owning requirements

| Owner | Scope |
| --- | --- |
| [Identity](identity.md) | Person, roles, authentication, sessions, privileged admission and general authorization |
| [WLT](finance.md) | Money, agreements, payment, exposure, custody obligations, refunds, beneficiary rights and settlement |
| [DSH](commerce.md) | Store, channels, catalogue, stock, commerce, fulfillment, workforce and bounded operations |
| Product (this file) | Product breadth, cross-owner behavior, applications and service expansion |

The [founding engineering specification, revision 1.1](Sambthwani-Engineering-Specification-20261210.md) is a historical discovery reference. Its candidate technologies, proposed policies and historical status do not replace these owners, the live Project or actual authorization. This initial owner specification refines the source ideas; detailed contracts, provider decisions and actual acceptance remain open. Do not import reference code, protected assets, legacy governance or implementation status.

## Product-wide behavior

Each fact has one accountable owner. Identity establishes the person and general privilege; the affected resource owner rechecks current authority. WLT determines monetary effects; DSH determines commercial and fulfillment transitions. Direct contracts or justified owner-backed events preserve the operation identity, version, failure, rejection and readback; no frontend or intermediary determines committed results. Derived search, reports, notifications, maps and recommendations are nonauthoritative.

A single Store order never merges obligations of several merchants. A cross-owner or multi-Store operation reports incomplete/unknown effects honestly and reconciles by original identities before retrying. Record attributable outcomes and retain legal rights through changed rules, roles, versions and failures. Future services reuse permitted contracts without creating another person identity, wallet or ledger. Do not prebuild speculative modules.

## Applications and experience

| Surface | Target journeys |
| --- | --- |
| Customer | Discovery, public direct Store, catalogue, cart, checkout, wallet, order tracking, communication, cancellation/refund requests and account |
| Merchant | Store admission and selection, catalogue/offer/import/stock, schedule, order preparation, staff and Captain affiliation, content and financial reads |
| Captain | Standing and availability, offers, assignment, handoff, active mission, proof, exceptions, authorized balance/funding and earnings |
| Operator | Scoped operations, Stores, catalogue, marketing/design, finance, workforce and policy management |

One surface per role; public direct Store is a Customer web presentation, not a separate commerce app. Arabic/RTL, accessibility, responsive interaction, minimal necessary input, meaningful empty/error/loading/offline states and safe interruption recovery apply to every relevant journey. One design/token authority, not a new rendering engine per domain. Store design and Operator content editing are scoped views of the same authorized content lifecycle, not publication or financial authority. The policy workspace exposes approved versioned settings at their owning service; presentation cannot bypass safety or enable an unimplemented capability.

Intelligent features are optional and require reliable owner facts, demonstrated value, scope and separate acceptance. No core workflow requires a model. No autonomous financial/security decision or invented measurement. Preserve a direct task-oriented Captain experience.

## Technical direction and acceptance

Go is the owner-approved preferred direction for independently developed backend code; TypeScript is the frontend direction. Prefer proven legally compatible native components and their original extension language over reimplementation. Engine, framework, deployment topology and versions are selected by evidence in [foundation selection](https://github.com/bthwani2-boop/Sambthwani/issues/3). See [engineering](../governance/engineering.md) for scoped acceptance, not a substitute for actual tests.

Initial integration journeys: independent role admission; Store admission to publication; central/private catalogue to eligible checkout; single and multi-Store orders; the three fulfillment modes; private communications; cancellation/adjustment and exception resolution; funding, cash coverage, collection and beneficiary settlement; denied cross-owner access and recovery. Prove the applicable actual surfaces, owners, durable readback and negative cases. A full UI build or successful HTTP response alone is not acceptance.

## Discovery provenance and scope

[Product discovery](https://github.com/bthwani2-boop/Sambthwani/issues/2) reconciles Samrim current and archival product knowledge and Fleetbase functional evidence. Samrim's current 26 capability identifiers are mapped by subject in the three owner specifications; this is not a capability ceiling. Fleetbase's installed-source census is not behavioral parity. Source revisions, unresolved questions and verification evidence remain recorded in the founding reference and owning issues; no old implementation is treated as accepted. Future services, legally restricted operations, actual financial terms and provider activation require their respective scope and authority.
