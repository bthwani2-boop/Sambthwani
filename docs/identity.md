# Identity requirements

This is the owning discovery specification for human identity and access in Sambthwani. The requirements below express the target; they do not assert implementation, an adopted provider or permission to activate protected accounts. Product-wide boundaries are in [product](product.md).

## ID-01 — Person and role admission

One stable person identifier survives contact changes and independently admitted Customer, Merchant, Captain and Operator roles. A role is not Store ownership, employment, delivery affiliation, an account balance, beneficiary status or a resource grant. Enrollment verifies a purpose-bound contact/factor, denies disabled-role reactivation through first enrollment, serializes duplicate admission and preserves the original result after an interrupted response. A recipient of another person's order need not hold an account and acquires no buyer or payment rights.

Acceptance: register and re-enter the same person under distinct admitted roles; deny duplicate, unauthorized, expired, conflicting and revoked enrollments; read the same person and separate roles from Identity.

## ID-02 — Authentication and session lifecycle

Identity owns verification, credentials, authentication, role-bound session issuance, renewal, logout, revocation and recovery. Use native standards and audited libraries; no independent application token issuer or password/cryptography implementation. Challenge expiry, attempt limits, replay protection, current authorization, secure credential storage and privacy-preserving errors are mandatory. Public Store and marketplace customers use one person identity without assuming shared cookies across domains. A cross-origin handoff must be explicit, bounded and protected; never place credentials in a Store URL.

Acceptance: verify actual valid/invalid authentication, renewal races, replay, logout, role suspension, interrupted recovery and device/session isolation; deny stale or forged authorization on every affected owner.

## ID-03 — Privileged administration

Operator admission, credential enrollment, signed authentication, recovery and resource authorization are separate ceremonies. Prefer user-verified WebAuthn/Passkeys for privileged access; require actual proof of origin, challenge, credential binding, user verification and revocation. Establish one protected initial administrative authority, with explicit finite grants and an audited succession/recovery path. An employment or access request never confers a grant. No unrestricted normal session or permanent bypass. Existing Samrim credentials, identifiers and registration must not be transferred.

Acceptance: prove authorized bootstrap and recovery in isolated development, denied duplicate bootstrap, wrong-origin/replayed challenge, unauthorized invitation, revoked privilege and separate financial duties. Production activation requires separate authority and actual risk proof.

## ID-04 — Owner-scoped authorization

Identity provides verifiable identity and general privileges. DSH and WLT authorize their own resources against current role, scope, ownership, delegation and applicable business rules; inability to verify must deny protected operations. An application may hide actions but cannot authorize them. Rechecking authority for a protected effect and authorizing readback of its committed result are distinct; revocation must not disclose previously authorized private results or erase historical owner obligations. Define the owner-specific authority check and its concurrency boundary before implementation; never infer atomic cross-owner revocation from a signed token or cached grant alone. Resource-context changes clear prior private views and reject stale responses. Record attributed sensitive decisions without leaking credentials or unnecessary personal data.

Acceptance: test cross-store and cross-person IDOR, wrong role, revoked grant during a request, expired session, unauthorized exports/files/notifications and independent role suspension. Check actual denial and durable owner readback, not navigation alone.

## Traceability and open decisions

Source ideas: Samrim current product census IDENTITY_ACTIVATION_SESSIONS and identity/platform/HR owner requirements at the read-only revision recorded in the [founding reference](Sambthwani-Engineering-Specification-20261210.md). Corresponds to founding ID-01 through ID-06. Provider, verification channels, credential and session lifetimes, recovery authority, abuse thresholds and exact API/role schema remain subject to adoption evidence. No legacy account or migration is assumed.
