# Engineering and acceptance

## Execution

Establish the correct target from requirements, ownership, contracts and consumers first. Prefer reuse of proven and legally compatible components, native configuration, generation and extension before independent implementation. No parallel engines, unnecessary intermediary services, speculative scaffolding or duplicate sources of truth.

For a proven defect assess the complete affected foundation and class of defect, including files, contracts, consumers, data and runtime. DELETE proven unnecessary or superseded elements after safe transition; REFOUND necessary defective foundations at their owner and migrate every affected consumer; KEEP necessary proven sound elements. Do not patch symptoms or rewrite healthy foundations without justification.

Use specifications and native tools proportionate to the work. Compare candidate sources remotely first; run only candidates whose behavior needs proof. Pin exact source and dependencies when adopted. Use native tooling (including Spec Kit, Graphify, UI/UX tooling when applicable) without creating duplicate governance or engines.

## Evidence

For each scope determine mandatory acceptance criteria and verify actual behavior on the candidate: architecture, contracts, consumers, data integrity, authorization and isolation, rights, finance, concurrency, rejection, failure, recovery, performance and applicable user journeys. Use native tests and actual runtime/device interactions where required. Review failures and their cause; do not weaken checks or accept cached/stale evidence. Protect tests from unjustified changes. No PASS for unrun or blocked criteria.

During development, execute the affected native checks and review significant completed changes; do not repeat remote analysis on every local edit. At delivery, evaluate the complete candidate and its consumers. Native CI may avoid runtime execution only when unchanged runtime inputs establish non-applicability; ambiguous changes, executable inputs and changes to controls require full applicable verification. Record non-applicability separately from test success, and reuse evidence only after verifying its inputs and scope. Dependency integrity and live vulnerability checks remain mandatory on every delivery because external advisory data can change without a source change. Cancel superseded PR runs without cancelling trunk verification. Use SonarQube CLI and CodeRabbit CLI when their targeted analysis or local review adds evidence, rather than repeating equivalent remote analysis or review without cause.

Record actual command/check evidence, candidate SHA, environment and relevant limitations on the owning issue. CI/build success alone is not operational acceptance. Separate implementation, delivery, engineering, runtime and production acceptance; reopen if evidence is invalidated.

## Delivery

Use GitHub Flow with one protected integration trunk (`main`) and one short-lived task branch from the current remote trunk per coherent engineering increment, not per individual edit. Include all related changes and verified commits in that branch. Submit one pull request per increment and address its findings within the same branch and pull request. Merge only after satisfying all applicable mandatory acceptance criteria.

Execute independent authorized scopes in parallel where beneficial, preserving ownership, dependency boundaries and a single writer for conflicting resources. Do not delay a completed increment for unrelated work or create unnecessary branches, pull requests, repeated checks, administrative coordination, permanent integration branches or custom merge coordinators.

Commit coherent verified owned changes locally and push task branches fast-forward. Check owned paths, diff, index, secrets, outgoing commits, HEAD, remote, upstream, protection and applicable checks. Never force push, reset, rebase or stash shared work.

Use GitHub's native branch rules and squash merge with linear trunk history. Require fresh native documentation, build, security and integration checks before merge; require resolution of review threads. Review independence is mandatory where the affected scope requires it; no routine human approval is required otherwise. SonarQube Cloud may supply an enforced quality gate after its applicable free-plan rights, actual analysis, coverage and gate behavior are verified. CodeRabbit is advisory review evidence, not an approval authority; verify its findings and fix established defects at their owner. Do not duplicate the native checks, introduce a second gate engine, or claim an unavailable integration is enforced.

A skipped, neutral, absent, failed or stale applicable check is not acceptance even when GitHub considers its status mergeable. Keep mandatory PR jobs unconditional for their applicable scope. Bind every delivery decision to the verified PR head SHA and current trunk SHA, including actual successful required executions, scoped engineering evidence and independently required reviews. Reverify and renew the decision if either SHA changes. Do not arm queued auto-merge for mutable task branches; keep repository auto-merge disabled while it cannot enforce this evidence binding. Once all criteria and authority are established, the agent performs the native immediate squash merge with the verified expected head SHA and strict up-to-date branch protection. Never bypass branch rules. Verify the resulting remote full SHA, tree and post-merge CI; delete only finished task branches. Preserve unmerged work and reconcile conflicting ownership without rewriting others' history. Update issue evidence and Project status; continue independent authorized ready scope during active execution.
