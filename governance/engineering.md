# Engineering and acceptance

## Execution

Establish the correct target from requirements, ownership, contracts and consumers first. Prefer reuse of proven and legally compatible components, native configuration, generation and extension before independent implementation. No parallel engines, unnecessary intermediary services, speculative scaffolding or duplicate sources of truth.

For a proven defect assess the complete affected foundation and class of defect, including files, contracts, consumers, data and runtime. DELETE proven unnecessary or superseded elements after safe transition; REFOUND necessary defective foundations at their owner and migrate every affected consumer; KEEP necessary proven sound elements. Do not patch symptoms or rewrite healthy foundations without justification.

Use specifications and native tools proportionate to the work. Compare candidate sources remotely first; run only candidates whose behavior needs proof. Pin exact source and dependencies when adopted. Use native tooling (including Spec Kit, Graphify, UI/UX tooling when applicable) without creating duplicate governance or engines.

## Evidence

For each scope determine mandatory acceptance criteria and verify actual behavior on the candidate: architecture, contracts, consumers, data integrity, authorization and isolation, rights, finance, concurrency, rejection, failure, recovery, performance and applicable user journeys. Use native tests and actual runtime/device interactions where required. Review failures and their cause; do not weaken checks or accept cached/stale evidence. Protect tests from unjustified changes. No PASS for unrun or blocked criteria.

Record actual command/check evidence, candidate SHA, environment and relevant limitations on the owning issue. CI/build success alone is not operational acceptance. Separate implementation, delivery, engineering, runtime and production acceptance; reopen if evidence is invalidated.

## Delivery

Use GitHub Flow with one protected integration trunk (`main`) and short-lived task branches from the current remote trunk. Create no permanent integration branch or custom merge coordinator. Commit coherent verified owned changes locally, push the task branch fast-forward and submit a pull request. Check owned paths, diff, index, secrets, outgoing commits, HEAD, remote, upstream, protection and applicable checks. Never force push, reset, rebase or stash shared work.

Use GitHub's native branch rules and squash merge with linear trunk history. Require fresh native documentation, build, security and integration checks before merge; require resolution of review threads. Review independence is mandatory where the affected scope requires it; no routine human approval is required otherwise. SonarQube Cloud may supply an enforced quality gate after its applicable free-plan rights, actual analysis, coverage and gate behavior are verified. CodeRabbit is advisory review evidence, not an approval authority; verify its findings and fix established defects at their owner. Do not duplicate the native checks, introduce a second gate engine, or claim an unavailable integration is enforced.

A skipped, neutral, absent, failed or stale applicable check is not acceptance even when GitHub considers its status mergeable. Keep mandatory PR jobs unconditional for their applicable scope. Before authorizing auto-merge or merging, verify actual successful required executions and scoped engineering evidence against the exact candidate and current trunk, including independently required reviews. Use the native merge operation only after all mandatory criteria and authority are established; never bypass branch rules. Verify the resulting remote full SHA, tree and post-merge CI; delete only finished task branches. Preserve unmerged work and reconcile conflicting ownership without rewriting others' history. Update issue evidence and Project status; continue independent authorized ready scope during active execution.
