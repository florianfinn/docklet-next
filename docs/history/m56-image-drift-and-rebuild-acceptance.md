# M56 image drift and Rebuild and deploy acceptance — 2026-12-09

The accepted package is main `9e22c12ade98e9e6f1d7d7c80f4e92b6a28d776e`. It is the squash of the
[M56 closing PR #819](https://github.com/florianfinn/docklet-next/pull/819) from head `6b5f7d1f`.
It differs from the last candidate package `81847204` only by a design-note text update and two
merges of main that touch no M56 path. The sandbox kit built every package locally from the
exact source.

This file records sandbox acceptance only. It is not a product release, a published image or a
production deployment.

## Integrated steps

M56 (closing #818) covers #816 and #817. It raises the agent-hub contract to 31 and adds no
database migration.

- **Contract 31 (S1).** `ServiceUpdateInfo.runningImageRefs` (at most four) and
  `runningImageRefsTruncated`, `DeployOptions.pullPolicy: build` and `imageDriftAccepted`,
  `Details.buildServices` on the compose read, and the codes `compose.image-drift` and
  `deploy.rebuild-unsupported-agent`. Contract-30 agents stay compatible.
- **Image drift (#816, S2).** A service is in drift when its `image:` uses a variable, a container
  runs a reference other than the resolved one, and that reference is not the last deployed one.
  Stack rows and the update dialog name the service and its running image instead of "built
  locally". Every Compose up except restore refuses with `compose.image-drift` when it would
  recreate a drifted service, unless the request carries a matching confirmation; the scope is the selection with its `depends_on` dependencies,
  `restart: true` dependents and namespace dependents, and the whole stack for deploys and
  whole-stack updates. Updates refuse before admission with HTTP 409, before the baseline check.
  The confirmation sends `imageDriftAccepted` bound to the shown running references; the consent
  is part of the request digest and gate key and needs Full access.
- **Rebuild and deploy (#817, S3).** A runtime-admitted deploy with `pullPolicy: build`: every
  service with a `build:` section is rebuilt with base images pulled and the layer cache kept;
  other services keep a normal deploy's decision. It is offered in the stack detail Redeploy
  dropdown, the row menu, the update dialog and the rebuild advice. The hub sends it to a remote
  agent only when the admitted session reports contract 31 or later. A deploy now marks its point's
  effect and invalidates the baseline right before Compose creates containers, so a failed pull
  or build leaves containers and baseline untouched and the point unused.

Roles:
- The Claude main thread planned the milestone, wrote the design note, implemented S1 and the S3
  backend, fixed every review and acceptance finding, and integrated the worker steps.
- Codex workers implemented S2 and the S3 web part.
- Each step was reviewed by the other provider. Codex ran the design review, the closing review
  and all sandbox runs.

| Review | Outcome |
| --- | --- |
| Design review (Codex) | Failed with eight blockers; folded into the design note before the kickoff questions. |
| S2 drift (Claude) | Failed: guard scope missed `depends_on`, whole-stack and scheduled updates; re-confirm reran a redeploy. Fixed with red proofs; verify (Claude) passed. |
| S3 backend (Codex) | Failed: baseline invalidated before image preparation, consent missing from the request identity, code missing from the message enums. Fixed with red proofs; verify (Codex) passed. |
| S3 web (Claude) | Failed: built-locally reason lost beside the action, re-confirm path untested. Fixed with red proofs. |
| Acceptance fixes (Codex) | Failed: build service names reached only the compose read the web did not map; notice and loading text untested. Fixed with a test through the real HTTP adapter and producer bytes. |
| Closing review (Codex) on `6b5f7d1f` | Passed; one documentation note moved to #820. |

Decisions:
- Maintainer: K-1 drift warns and asks for confirmation; K-2 drift only for variable-based
  images; K-3 rebuild pulls base images and keeps the cache, no toggle; K-6 the run may merge
  after acceptance, no release, no deployment.
- Main thread (posted on #818): K-4 explicit rebuild overrides a build service's own
  `pull_policy`; K-5 action placements; AUTO-1 refused runs carry the code only; AUTO-2 drift with
  more than four running references offers the remedy only; AUTO-3 update refusals stay
  pre-admission HTTP 409.

## Results

Hosts are the sandbox's hub-local host H, Direct agent D and Edge agent E. The hub UI was driven
in Chromium. Drift fixtures were started outside Docklet with a variable set only for that
Compose invocation.

| Run | Package | Verdict | Cells |
| --- | --- | --- | --- |
| Candidate | `8df2218c` | Not accepted | C1, C2b, C3, C4, C6, C8 and REG passed; C2 H/E (baseline refusal before drift), C5 H/E (build service not named) and C7 H (failed build invalidated the baseline) failed. |
| Delta 1 | `504cef43` | Not accepted | C2 H/E, C7 H, C8 H and REG H passed; C5 H/E still failed. |
| Delta 2 | `81847204` | Accepted | C5 H/E passed; REG H/D/E exit 0. |
| Exact main | `9e22c12a` | Accepted | REG H/D/E, C1 H and C5 H passed; served bundle matched the build; every M56 fixture removed. |

Matrix cells (no exclusions):
- C1 the update popover and stack detail name the drifted service and its running image, with the
  remedy, and no "built locally" text.
- C2 Deploy now, Redeploy and Rebuild and deploy open the drift confirmation; Cancel sends nothing;
  an API deploy fails with `compose.image-drift`; a whole-stack update is refused with HTTP 409;
  containers and restore points unchanged.
- C2b stale consent is refused; the UI confirmation deploys the definition image.
- C3 a `.env` symlink beside the Compose file and Shut down plus deploy remove the drift; Stop with
  kept containers does not.
- C4 no drift for literal images, images edited in Docklet or same-tag rebuilds.
- C5 Rebuild and deploy names the build services, base-image pull and restore point, and replaces
  image and container; a restore point exists for the run.
- C6 restoring that point brings back the previous image.
- C7 a failed build leaves container, image and baseline unchanged.
- C8 the action appears only for stacks with build services. The frozen criterion said the update
  dialog shows the button instead of the "built locally" line; the accepted product keeps both
  (S3 web review fix, placement K-5). The runner recorded PASS with both visible.
- REG standard kit regression.

## Limits and follow-ups

- The refusal for agents below contract 31 (`deploy.rebuild-unsupported-agent`) is covered by
  automated tests only; the sandbox has no contract-30 agent.
- The first hub regression on the candidate failed because a notification covered the install
  button; the rerun passed.
- #820: nonblocking review notes (attribution parity, hidden services, presentation, test gaps,
  pruning of remembered drift intents, design-note wording).
