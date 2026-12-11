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

## Cross-owner outcome contract

The initiating business owner assigns a stable operation identity before invoking any external effect and binds that identity to the authorized intent, including relevant entity, version and amount/unit or agreement references. The receiving owner validates current authority and its own invariants, then provides a durable outcome reference. An identical retry cannot create another effect; a changed intent under the same identity is a conflict. The receiving owner must authorize disclosure of the existing result separately from execution of a new effect. Revocation denies subsequent protected execution or disclosure without erasing the committed outcome or preventing an independently authorized owner reconciliation. A caller that cannot establish its rights receives only the permitted refusal, not private result details. Do not prescribe a transport, a new workflow engine or a distributed database transaction solely to implement these semantics.

An operation that depends on several owners may have a committed effect at one owner and an unresolved effect at another. The initiating owner records the known effect references and reconciles the unresolved outcome through the original identities. Timeout, transport failure, client termination and a missing acknowledgement are not proof of rejection. Do not release stock, reassign custody, repeat a debit or announce completion by inferring a missing result. Compensation is a new attributable, authorized owner operation linked to its original effect, not erasure of committed history. The affected owners retain their own durable records; a composed status is a read model and never a second owner.

| Scenario | Required observable outcome |
| --- | --- |
| Checkout response is lost after a WLT effect | Reconcile the original payment references; at most one confirmed order and one effective initial payment-allocation set per Store child of the same checkout intent; recover or lawfully compensate the original stock and money effects. Mixed tender may contain several payment legs; later authorized adjustments retain the original allocation and their own operation identities |
| A later Store child cannot complete | Preserve independent committed children, disclose the partial result, and reconcile or compensate only affected obligations |
| Two Captains accept one opportunity | At most one effective assignment; any losing or unresolved WLT reservation is reconciled without double use or premature release |
| A Captain is reassigned after custody began | Deny ordinary reassignment until the authorized custody recovery and relevant WLT outcome are proven |
| Cancellation conflicts with collection or pickup | Resolve the authoritative stage and effects; apply only permitted transitions and original-reference financial adjustment |
| A provider or owner reports an unknown settlement | Retain the unresolved obligation; query the original reference before any retry and deny a second settlement |
| Authorization is revoked or scope changes during a request | Enforce current authority at the actual protected owner; no stale client response grants rights or leaks another scope |

Acceptance requires actual interruption, concurrent and negative-path tests against the selected owners, including restart and durable readback. Define the exact owner API outcomes, deadlines, retry and compensation contracts as part of each implementation, with explicit treatment of unresolved results. See [DSH](commerce.md) and [WLT](finance.md) for local invariants.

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

Identity, WLT and DSH specify accountable business domains, not mandatory deployment units. Select the best integrated platform or combination of native components against complete product journeys and decisive gaps through [foundation selection](https://github.com/bthwani2-boop/Sambthwani/issues/3). Go and TypeScript are preferences for independently maintained code, not reasons to reject or rewrite a better reusable foundation. Prefer the simplest justified deployment topology and retain the original extension language of adopted components. See [engineering](../governance/engineering.md) for the decision and acceptance policy.

Initial integration journeys: independent role admission; Store admission to publication; central/private catalogue to eligible checkout; single and multi-Store orders; the three fulfillment modes; private communications; cancellation/adjustment and exception resolution; funding, cash coverage, collection and beneficiary settlement; denied cross-owner access and recovery. Prove the applicable actual surfaces, owners, durable readback and negative cases. A full UI build or successful HTTP response alone is not acceptance.

## Discovery provenance and scope

[Product discovery](https://github.com/bthwani2-boop/Sambthwani/issues/2) reconciles Samrim current and archival product knowledge and Fleetbase functional evidence. Samrim's current 26 capability identifiers are mapped by subject in the three owner specifications; this is not a capability ceiling. Fleetbase's installed-source census is not behavioral parity. Source revisions, unresolved questions and verification evidence remain recorded in the founding reference and owning issues; no old implementation is treated as accepted. Future services, legally restricted operations, actual financial terms and provider activation require their respective scope and authority.
