# DSH requirements

DSH owns Store, commercial catalogue, inventory, order, fulfillment and bounded operational records. WLT owns monetary truth and Identity owns person identity and general privileges. Requirements are target discovery, not proof of delivery.

## DSH-01 — Store and channel

A Merchant may manage multiple independently identified Stores; each Store has one current relation, DIRECT or MARKETPLACE. DIRECT permits eligible direct commerce only; MARKETPLACE adds eligible marketplace commerce to the same direct foundation. Both use the same canonical Store, catalogue, order and fulfillment model. A relation change preserves identity, public link where eligible, historical orders and obligations. Admission, publication, operating schedule, method availability, geography, financial agreement and sellable Offer eligibility are independent. New Stores begin as drafts without invented stock, hours or activation. Authorized creation and conversion require current eligibility, attributable versioned changes and exact replay.

Acceptance: one Merchant creates and selects two Stores, denied unrelated access; reject DIRECT marketplace checkout and missing readiness; verify eligible direct and marketplace reads from one Store; exercise safe relation change, concurrent registration and unchanged historical orders.

## DSH-02 — Resource grants and workforce

Store ownership, delegated Store grants, employment and Captain membership are distinct from Identity role. Delegation is explicit, finite, attributable and revocable, not unrestricted merchant impersonation. Bounded workforce supports employer-scoped employment history, jobs, documents and authorized attendance when admitted; no general payroll or employment-driven financial/Identity authority. An employee can have more than one employer and at most one linked person per employment record. Store/role/context changes must prevent stale private results.

Acceptance: prove current and revoked scoped grants, cross-employer and cross-Store denial, interrupted registration/replay, distinct employment and Identity admission, and attendance correction history without financial effects.

## DSH-03 — Catalogue, offers and inventory

Separate Product identity from sellable Variant, Store Offer and inventory ownership. Shared and private Store-scoped products use one model with distinct scope; a Merchant may use shared identities without changing them. Taxonomy supports compatible hierarchical categories and typed attributes. Identifiers, Store SKU, media rights and variant identity are distinct. Offer owns current commercial price, pricing unit, sale terms and offer availability for one Store/Variant; it references the applicable stock identity when finite stock is tracked. A simple product has a sellable identity; restaurant modifiers are bounded order customization, not artificial variant duplication. Discrete, measured and variable-measure quantities retain exact units; requested quantity and actual fulfilled measure remain separate.

One canonical DSH inventory foundation owns the physical stock identity, location scope when relevant, quantities, reservations and movement history. Direct and marketplace sales using the same physical stock compete for the same available quantity. Do not copy the same physical quantity into separately writable offer, channel or location totals; distinct physical locations have distinct stock records inside the same inventory foundation. An inventory owner may materialize its own derived quantities transactionally with movements; projections never authorize changes. Reserve, consume, release and adjust under stable operation identities with exact units and current stock authority. Availability-only offerings do not invent finite quantities. Stock in transit, received quantities, damaged/unavailable quantities and saleable quantities must remain distinguishable when those capabilities are admitted. Multi-location purchasing, transfers, lots and expiry are optional extensions of this same owner, not separate stock engines; select them only for demonstrated operational or legal need.

Import/export supports bounded CSV/XLSX preview, resolution, explicit commit, durable row outcomes, scoped retries and held ambiguous records. Do not execute spreadsheet formulas or guess matches. Store sections organize eligible items, not an alternative taxonomy. Discovery uses approved Store/Offer visibility and does not publish private drafts.

Acceptance: shared identity with independent offers, private scope denial, barcode ambiguities, modifiers/min/max, exact measured quantities, simultaneous last-unit reservations across direct and marketplace, stock movement and hold conservation, duplicate reservation/release/consumption, denied cross-Store access, quantity readback after interruption, partial import and retry, invalid price/quantity/media, and no duplicate catalogue or inventory writer. Where location, purchasing, transfers or lots are admitted, prove partial receipt, in-transit exclusion from available destination stock, cancellation/reconciliation, expiry or quarantine as applicable and unchanged historical movements.

## DSH-04 — Coverage, discovery and checkout

Service cities, actual geographic coverage, address and selected fulfillment eligibility are independent from publication. Discovery and direct storefront use current owner-backed facts. The purchasing person may designate a separate recipient with only necessary contact details. Checkout uses an authoritative quote and revalidates price, inventory, modifiers, promotions, availability, mode, address, permission and WLT eligibility. No client-calculated final price. Bind an exact request and operation identity before a financial effect. A multi-Store checkout coordinates distinct Store orders, not a merged merchant liability or second order writer. Expose partial and unknown child results; reconcile by original identities.

Acceptance: prove direct/marketplace eligibility, out-of-area and stale quote denial, mixed Store basket, separate order snapshots and allocations, unavailable mode, buyer/recipient isolation, concurrent stock and duplicate checkout, partial completion and interrupted response recovery.

## DSH-05 — Order lifecycle and exception handling

Order confirmation freezes Store, items, variants, quantities, modifiers, effective price, channel, mode, address/recipient as applicable and WLT agreement references. Actual fulfillment, cancellation and lawful substitutions/removals/quantity corrections create attributable separate transitions/adjustments, not edits to confirmation history. Material changes require the applicable buyer authorization and WLT resolution of any monetary delta. Separate the Store Order stage, current assignment and goods custody, payment collection, WLT obligations and composed checkout outcome. A confirmed physical delivery remains a physical fact even when its financial effect is unresolved; never mark the integrated operation financially settled or successful on that basis alone.

### Order transition contract

The following stages and actions are semantic requirements, not adopted API enum names, a generated state machine or a second lifecycle engine. DSH serializes competing transitions using the current owner record and expected version. Every action has an attributable actor, stable intent identity, effective policy/version and durable readback. The confirmed mode determines the readiness path; all three modes use the same Store Order owner.

| From | Authorized action and required facts | Result |
| --- | --- | --- |
| Unconfirmed checkout | Buyer confirms the exact quote; DSH validates eligibility, stock and applicable WLT authorization | Created Store Order with immutable confirmation snapshot only after required effects are verified; otherwise retain the original checkout intent and unresolved outcome without announcing confirmation |
| Created | Owning Store scope accepts the current Order | Merchant accepted |
| Created | Owning Store scope rejects before committed fulfillment | Rejected; reconcile original reservations and obligations |
| Merchant accepted | Owning Store scope starts preparation | Preparing |
| Preparing | Owning Store scope confirms actual readiness under the frozen platform-Captain mode | Ready for platform dispatch |
| Preparing | Owning Store scope confirms actual readiness under the frozen Store-Captain mode | Ready for Store-Captain handoff |
| Preparing | Owning Store scope confirms actual readiness under the frozen customer-pickup mode | Ready for customer pickup |
| Either Captain readiness path | Current eligible assignment, Store-side confirmation and assigned Captain's bound transfer proof | Goods custody transferred to exactly one Captain; readiness or assignment alone never implies pickup |
| Captain custody | Current authorized Captain records valid delivery evidence for the exact Order and assignment | Delivered operational fact; collection and monetary settlement remain separately attributable |
| Captain custody | Actual failed delivery, mismatch or unknown transfer/collection | Explicit recovery-required outcome; preserve custody and unresolved financial obligations |
| Ready for customer pickup | Owning Store scope verifies authorized pickup and exact Order-bound evidence | Picked up; no Captain assignment or fictional delivery event |
| Lawfully cancellable nonterminal stage | Authorized cancellation with current policy, expected version, reconciled custody and applicable financial effect | Cancelled; retain history and resolve original stock and financial obligations |
| Delivered, picked up, rejected or cancelled | No ordinary transition back to an active sale | Authorized read and exact committed replay; eligible dispute/refund/adjustment uses a separately attributed operation |

No generic completed state erases the distinction between delivery, pickup, rejection and cancellation. A failed delivery attempt is not terminal success or proof of returned goods. Before custody, lawful reassignment supersedes the previous assignment and handoff, and reconciles the associated holds. After custody, ordinary reassignment and cancellation cannot discard the goods obligation: require authorized recovery, return or transfer evidence. Never derive financial authorization from a UI progress label.

Cancellation policy is versioned and bound to the Order. A candidate customer-before-acceptance policy from Samrim permits only the purchasing person to initiate direct cancellation while still created and eligible for pre-collection cancellation; otherwise use authorized Operations review where admitted. This is a policy candidate, not a newly activated commercial entitlement. A request for review is not cancellation. A later policy change cannot retroactively grant or remove rights. Concurrent acceptance, cancellation, payment and custody must resolve against the original operation identities and current owner version; the losing request must not create a second effect. See [cross-owner outcome contract](product.md#cross-owner-outcome-contract).

Bounded operation cases may track actionable delays, contact verification and failure. A single current case/claim per defined occurrence, attributed outcome, version and evidence-bound resolution prevent duplicate or fabricated closure. A candidate early-order contact policy from Samrim uses distinct confirmed completed orders; exact thresholds and scope need explicit adoption. A contact decision is not payment or delivery authority. Support bounded incident/refund review and feedback without converting the completed order into a new sale or inventing generic CRM/returns.

Acceptance: prove competing accept/cancel, invalid transitions, actual measure/consent adjustments, stage-specific cancellation, unchanged history, case claim race/expiry, unknown payment and custody, repeated resolution and denied closure without qualifying evidence.

## DSH-06 — Private order interaction and content

One order-scoped conversation with current participant and recipient authorization, private attachment storage, bounded media and durable send/read identity. Withdrawn membership, wrong order or expired link must deny private content. Terminal order state closes fresh sends subject to admitted policy without erasing authorized history. Promotions use one authoritative eligibility and price engine with exact Store scope, usage limits, time, version, consent and WLT funding references. Content, sections, banners and short-form media use one review/publication lifecycle and canonical eligible targets; a promotion or media display never grants checkout or commercial publication.

Acceptance: deny unrelated attachment access and prospective Captain access, repeat message safely, validate content bytes/limits, reject expired/exhausted/cross-Store promotion and reconcile funding. Demonstrate takedown, invalid target, failed media and revoked grant.

## DSH-07 — Fulfillment and custody

Each confirmed order selects exactly one admitted mode: platform Captain, Store-affiliated Captain, or customer pickup. A Store affiliation has its own invitation/acceptance/revocation and does not activate platform dispatch. Assignment serializes competing offers, checks current standing, Store membership where applicable, coverage and WLT exposure authorization before commitment. Prospective Captains see only coarse area; assigned parties see minimum task details. Store confirms readiness and transfer to the authorized Captain once; delivery records actual custody/proof separately from financial collection. After custody, reassignment needs lawful recovery. Customer pickup has no fictitious Captain assignment, required delivery address or platform-Captain cash exposure. Any eligible cash collection by the Store remains a WLT-governed obligation under its actual agreement. A mode cannot silently change when unavailable.

Acceptance: prove mode eligibility, denied affiliation, simultaneous acceptance, stale assignment, WLT rejection/unknown outcome, store handoff mismatch, pre/post-custody reassignment, recipient proof, offline/replay, failed delivery/return and pickup proof. Verify affected real apps and durable readback.

## DSH-08 — Geographic and operational capabilities

Presence, opportunity summaries and active-mission location are distinct. DSH owns eligibility and privacy-scoped location facts, not an independent tracking or dispatch truth. An available Captain submits a bounded recent presence sample for authorized ranking; an outstanding offer is not assignment and must not erase useful fresh presence merely by being offered. Offline, suspension, expiry or assignment makes dispatch presence ineligible. Opportunity maps use privacy-thresholded coarse aggregates; suppress sparse or stale data rather than expose individual positions or invent zero demand. Precise customer destinations and individual Captain locations are never public opportunity data.

For an active platform mission, accept a current authorized assigned Captain's latest eligible fix only for the admitted task and authorized supervision. Reject stale, future, out-of-order or inappropriate-accuracy samples according to the effective policy; deny previous assignments and hide terminal, revoked or stale visibility. Customer and Merchant order progress is derived lifecycle information, not permission to view precise Captain GPS. Do not retain movement trails without a separate demonstrated lawful need and authority. The owner enforces physical expiry/purge in addition to access denial, and real OS permission/background behavior must be tested. When GPS, route or map results cannot be verified, report unavailable or unknown and do not invent location, ETA or assignment eligibility.

Fleet and vehicle management, maintenance, warehouse purchasing and optimization are candidates only where required; they do not justify a second Store, order or inventory engine. Policy and reports use owner-backed records, not hardcoded business values or independent writable summaries. Exact freshness, retention, privacy thresholds and tracking providers require justified policy and actual device/owner verification before activation.

Acceptance: verify competing offers preserve eligible presence until assignment or expiry; deny unauthorized and superseded mission samples, public precise location and sparse aggregate disclosure; prove stale/future sample rejection, actual device permission and background behavior, immediate visibility denial and physical expiry/purge, and truthful map/routing failure. Verify each admitted transition and terminal denial against the applicable owner and device, including interrupted readback.

## Traceability and open decisions

Samrim source ideas: EMPLOYEE_HR; PARTNER_ONBOARDING_STORE_PUBLICATION, STORE_RELATION_MODEL, STORE_OPERATIONAL_AVAILABILITY, STORE_SCOPED_ACCESS_DELEGATION; CENTRAL_CATALOG, CUSTOMER_STORE_CATALOG; SERVICEABILITY_ADDRESSES, CART_CHECKOUT, MULTI_STORE_CHECKOUT, ORDER_LIFECYCLE, ORDER_CONVERSATION, COMMERCE_PROMOTIONS, DISCOVERY_CONTENT; STORE_CAPTAIN_MEMBERSHIP, CAPTAIN_DISPATCH, STORE_CAPTAIN_HANDOFF, FINAL_MILE_DELIVERY, CUSTOMER_PICKUP. See founding ST, HR, CAT, INV, PRC, COM and FUL requirements. Exact order transition matrix, mode eligibility, commercial cancellation, geospatial providers, media limits, attribution and privacy retention require further discovery and actual proof. Fleetbase behavioral comparison remains unproven.
