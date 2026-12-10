# WLT requirements

WLT owns all authoritative monetary records and economic obligations. DSH supplies verified operational facts and quotes; it cannot mint money, post financial effects or decide that a provider transaction succeeded. This specification establishes target behavior, not an activated financial product, selected ledger or approved fee schedule.

## FIN-01 — Monetary records and atomic effects

Use one authoritative balanced ledger with exact integer currency units and explicit currency, immutable postings, linked reversals and reconstructible balances. A financial operation binds a stable identity to its exact authorized intent and result. An identical retry preserves the original effect and returns its result only to a currently authorized reader; a conflicting payload fails. Unknown outcomes reconcile before retry under the original identity, as governed by the [cross-owner outcome contract](product.md#cross-owner-outcome-contract). Distinguish available balance, holds, posted liabilities, receivables, earnings, provider settlement and physical custody. No application or second database writes a shadow balance. Owner-native transactional balance materialization is permissible only when it is derived from and conserved with the same committed ledger effects, and can be reconstructed and verified; a separate writable summary is not a monetary authority.

WLT is the owner of admitted currency identifiers, exact atomic-unit definitions, permitted ranges and versioned applicability. Supply an attributable immutable policy reference and its exact unit definition to quoting consumers through the owning contract. A currency code alone or a client-supplied scale is not admission. DSH may retain the verified historical reference and unit snapshot on a price or quote; it must not maintain a parallel writable currency registry or infer conversion rates. An unresolved owner response is not a definitive denial. Existing committed historical amounts retain their original meaning when a policy changes. No currency, rate or payment rail is activated by this contract.

Acceptance: prove conservation for each currency and operation, concurrent spending/reservation, invalid or overflowing units, unbalanced input rejection, duplicate/reordered provider events, rollback, recovery and reconstruction after interruption. Test actual chosen ledger, not an in-memory surrogate.

## FIN-02 — Commercial agreement

A Store has one effective version of its commercial model at a time: commission or subscription, with collector, applicable fulfillment modes, charge bases, fees, currency, rounding, effective dates and accepted rights specified independently of channel. Separate proposal, exact owner consent, independent financial review and effective activation. Review does not enable an unimplemented combination. Preserve earlier orders and open liabilities on change. A subscription grants only supported contracted capacity or services, not identity, publication, payment or ownership rights.

Acceptance: deny missing or stale consent, unauthorized/self-approval, incompatible fulfillment, simultaneous active versions and unsupported activation. Prove historical quote and posting invariance across a version change. Fee values, subscription billing intervals, taxes and permitted economics remain business/legal decisions.

## FIN-03 — Payment, collection and custody

Define one initial payment-allocation set for each confirmed Store Order, separate from beneficiary allocations. An allocation set contains exact nonnegative amounts in the order currency for each admitted tender and applicable charge component; the sum of those allocations equals the confirmed payable amount without double counting. Support eligible internal wallet, cash and mixed payment; external providers are funding or settlement rails, not the internal wallet. Distinguish the intended allocation from each actual hold, debit, receipt, collection and settlement; bind each effect to the original allocation leg and stable operation reference. Determine the responsible collector independently of Store channel, commercial model and fulfillment; distinguish platform-managed from Store-managed collection and the actual holder of cash. Freeze merchandise/delivery allocation, collector and relevant terms at confirmation. Later authorized adjustments reference the original set and retain attributable deltas; do not overwrite confirmed terms or treat a changed amount as an identical retry. Unsupported combinations deny rather than substitute.

Acceptance: exercise permitted and denied combinations of channel, agreement, collector, payment and fulfillment; conserve order totals and beneficiary distributions, reject wrong amount or currency, prove mixed tender has one initial allocation set with independent once-only effects for its legs, reconcile an interrupted leg without replaying a committed one, and prove no duplicate collection or obligation disappearance during order adjustment or cancellation.

## FIN-04 — Captain exposure and funding

For platform Captain cash exposure, an atomic WLT authorization must precede DSH assignment that creates the exposure. Reserve exactly the cash amount and prevent concurrent reuse of available cover. The Samrim policy candidate is stricter eligibility: unheld available cover must exceed the complete confirmed order payable when any cash is due, while only the cash portion is reserved. Validate and decide this policy explicitly; the strict threshold is not silently adopted as a commercial term. Pure prepaid orders have no COD hold. On proved collection, settle the original hold and receivable once. Before collection, release only when the relevant assignment or authorization is lawfully ended and the owner has evidence that the reserved exposure did not become a cash or custody obligation; cancellation, rejection, expiration and reassignment require their respective verified transitions. Expiration of a technical lease alone is not evidence that a cash obligation disappeared. Unknown or recovered custody remains open until reconciled. A new assignment cannot reuse an unresolved hold as if it were released. See the [cross-owner outcome contract](product.md#cross-owner-outcome-contract) for interrupted-operation semantics. Do not apply platform Captain COD or wage rules to a Store Captain solely because of affiliation.

Personal top-up, earned delivery entitlement, cash exposure and payout availability are distinct. Top-up alone does not increase withdrawable earnings or restore settled earnings.

Acceptance: test exact threshold boundaries, mixed cash-only reservation, simultaneous acceptance and withdrawal, denied insufficient cover, release before collection, posting after collection, duplicate events, reassignment and unresolved collection. Prove top-up cannot create earnings or a second payout.

## FIN-05 — Customer funding and refunds

Credit the internal customer wallet only on authenticated, attributable provider success and verified financial readback. Preserve gross amount, actual net settlement and any charged fee as distinct monetary facts under approved provider terms. Do not infer a provider fee or credit from a redirect. Refunds and adjustments reference the original economic event, permitted amount and authorization; preserve prior history and reconcile partial or uncertain effects. Default and exceptional return channels require explicit legal and commercial policy.

Acceptance: deny forged, repeated, unsuccessful, mismatched and unknown funding, verify fee conservation and provider matching; prove partial/full refunds, original hold release without extra credit, denied over-refund and interrupted refund recovery.

## FIN-06 — Beneficiary settlement and exceptional withdrawals

Derive merchant and Captain entitlements from qualifying DSH and WLT facts. Track platform receivables for Store-collected money when contracted, separately from payout and custody. Validate beneficiary identity, destination and current authority; distinguish request, hold, approval, transfer, evidence and independent reconciliation. Do not reduce a liability as settled before proof. An exceptional customer withdrawal is a separately authorized operation, not a routine self-service transfer or duplicate refund. Use exact allocation and statement matching with once-only settlement, including destination changes and reversed or unknown provider outcomes.

Acceptance: deny unauthorized recipient/destination changes, self-approval where duties must be separate, duplicate or over-payout, unrelated statement reference and mismatched receipt. Prove payout limits, unknown outcome retention, independent reconciliation, ledger conservation and durable rights.

## FIN-07 — Reporting and policy

Financial reports are authorized derivations of the ledger, accepted agreements and qualifying operations; a sale, cash collection, accrued entitlement, provider balance and settled payout are different measures. Every configurable monetary policy has explicit scope, version, time, authorization and validation. Historical agreements and postings do not change retrospectively. Provider fees, commission, tariff, markup, subsidy funding and subscriptions are separately attributable. Delivery markup and its allocation, fee liability, receivable offsets and compensation rules require verified accepted economics before activation.

## Traceability and open decisions

Samrim reference ideas: STORE_COMMERCIAL_AGREEMENT, ORDER_PAYMENT_COLLECTION, CUSTOMER_BALANCE_FUNDING, CAPTAIN_BALANCE_FUNDING, PARTNER_CAPTAIN_EARNINGS_SETTLEMENT and CUSTOMER_BALANCE_MANUAL_WITHDRAWAL. See [founding reference](Sambthwani-Engineering-Specification-20261210.md) WLT-01 through WLT-14 and FUL-09. The source is knowledge, not inherited activation or law. Exact account chart, posting matrices, permissible combinations, collector obligations, provider contracts, regulated activity, segregation of duties, reconciliation and retention requirements must be resolved and tested before financial activation. No real funds or production provider connections are authorized by this document.
