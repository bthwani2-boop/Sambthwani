# Engineering and acceptance

## Product and foundation

Deliver the complete product through working end-to-end increments. Compare integrated platforms and applications first, then modules, engines and libraries where they reduce total delivery, integration, operating and maintenance cost. Use existing evidence to eliminate unsuitable candidates. Reuse, configure, generate, extend, modify or fork, and implement only as justified by fit, rights, security and lifecycle cost; these are options, not mandatory stages. Prefer native extension and upgrade paths. Select a suitable foundation once the decisive gaps are resolved; reopen only on material new evidence. Do not hold unrelated work for candidate evaluation.

Use the simplest architecture meeting the product contracts. Domain ownership does not require separate processes, repositories, databases or network calls. Retain one authoritative writer and effect boundary for each fact; do not introduce duplicate engines, intermediary services, speculative abstractions or scaffolding. Prefer compatible technologies without rewriting suitable upstream components. Preserve working native conventions.

Correct the root cause at its owner. Assess the affected foundation, defect class and consumers; delete proven redundant or replaced assets after safe transition, refound structurally defective foundations, and keep sound necessary assets. A small root-cause fix is valid; neither partial symptom fixes nor unjustified rewrites are acceptable.

## Evidence and acceptance

Apply evidence proportionately to the intended decision:

- Discovery: functional fit, basic rights, support, cost and decisive exclusions.
- Isolated evaluation: rights and security for that use, actual behavior of decisive gaps, no real data or effects.
- Selection and integration: exact adopted versions, applicable rights and dependencies, owner boundaries, significant gaps, upgrade and operating fit.
- Delivery: verify the affected implementation, contracts, consumers and applicable controls.
- Release: prove all applicable mandatory product journeys, actual authority, security, financial integrity, resilience, rights and operating readiness before activation.

Do not require release-level proof for an isolated evaluation, or accept evaluation evidence as release approval. Use native tests and tools; reuse valid evidence by candidate, scope, inputs, dependencies and environment. Verify external facts that can change independently. Fix actual defects without weakening tests. Record material decisions, limitations and evidence at their owners, not in a duplicate checklist system.

Run affected tests during development, and fresh applicable protected checks at delivery. CI may omit runtime tests only when verified unchanged inputs establish non-applicability; ambiguous changes and control changes require full applicable verification. Keep dependency integrity and live vulnerability checks mandatory for existing delivery workflows. Cancel superseded PR runs, not trunk verification. Use SonarQube, CodeRabbit and other tools only when they add evidence; advisory results do not constitute acceptance. Distinguish not applicable, not run, blocked, failed and passed. CI alone is not product acceptance.

## Delivery

Use protected `main` and one short-lived task branch and PR per coherent engineering increment, with related verified commits and corrections in that PR. Execute independent authorized scopes in parallel; resolve real ownership conflicts and never delay completed work for unrelated work. Commit owned tested changes locally and push fast-forward. Check owned paths, diff, index, secrets, outgoing commits, HEAD, remote, upstream and protection. Never force push, reset, rebase or stash shared work.

Require applicable fresh native checks, review-thread resolution and independent review where required. SonarQube may become a native enforced gate only after applicable rights, coverage and behavior are verified; CodeRabbit is advisory. Bind acceptance to the exact PR head and current trunk, reverify when either changes. Keep queued auto-merge disabled while it cannot enforce that evidence binding. Perform native immediate squash merge with the verified expected head and strict up-to-date protection, only within authority; never bypass a denial. Verify the published SHA, tree and post-merge CI; delete only finished owned branches. Preserve blocked work, update the owning issue and Project status, and continue independent authorized work. Separate engineering, delivery, operational and production acceptance.
