# M54 deploy run diagnostics acceptance — 2026-12-05

The accepted package is main `9901ac4f4e16c949df94f425b240a55405bca883`. It is the squash of the
[M54 closing PR #771](https://github.com/florianfinn/docklet-next/pull/771) from head `0da790b5`
on top of main `16aa2ac9`. Its tree is identical to that tested head. The sandbox kit built every
package locally from the exact source.

This file records sandbox acceptance only. It is not a product release, a published image or a
production deployment.

## Integrated steps

M54 (closing #770) covers #764, #765, #766 and #767. It moves the agent-hub contract to 30
(additive; minimum agent contract stays 18). There is no database migration.

- **Confirmed container absence (#767).**
  - The runtime detail reports a service `not-created` only when the unscoped Compose container
    list succeeded and holds no container of that service under the loaded name, the stored
    observed name or the stack directory. A failed lookup never yields `not-created`.
  - Removed services show the grey "Stopped" badge and "Containers removed", omit the logs link
    and disable Restart; the header omits "Shut down" when all containers are removed (badge per
    maintainer decision K-8).
- **Image outcome per service (#766).** Deploy rows carry `pulled` or `current` from the daemon's
  final status after a successful pull of the service's own primary image; image preparation
  supplies `present`, `never`, `sibling` or `build`. Update pin pulls are not credited yet (#784).
- **Failed service and reason (#764).** A failed Compose wait names the service and reason
  (`unhealthy`, `exited (N)`, "Not healthy in time"). Admins also get a link to the stack's Health
  tab filtered to the service and the last probe line, read live, redacted and capped at 240
  characters (decision K-3).
- **Continue without waiting for health (#765).**
  - A running plain deploy or redeploy offers the control on hub-local, Direct and Edge hosts.
    Docklet runs `Create`, takes Compose's container snapshot, `Start` with `Wait=false` and then a
    port of Compose v5.6.0's final wait, pinned by parity tests against the SDK's own wait.
  - A first-wins state machine opens after the baseline invalidation committed and the wait
    finished its setup. If a terminal probe failure resolves the decision first, the wait
    returns that error and refuses a later skip. Acceptance is in memory (decision K-6).
  - A skipped deploy settles `success` with the warning `deploy.health-wait-skipped`; rows follow
    the decision. No baseline is captured; the previous restore point stays (decision K-2).
  - Agent route `POST /api/environments/0/runtime-runs/{runId}/skip-health-wait`, Edge command
    `runtime.skip_health_wait`; the hub sends it only over a connection whose admitted session
    reported contract 30.

Roles:
- The Claude main thread planned the milestone, wrote the design notes, implemented S1, the S4
  integration and every review and acceptance fix, and integrated the worker steps.
- Codex workers implemented S2, S3, the S4a final-wait port, S4bc (executor, hub route, contract
  30) and S4d (web).
- Each step was reviewed by the other provider: Codex for the main thread's work, Claude Opus for
  Codex work. Codex ran the closing review, every fix verify and all sandbox runs.

| Review | Outcome |
| --- | --- |
| S1 #767 (Codex) | Passed. |
| S2 #766 (Claude Opus), two Codex verifies | Failed twice (sibling label after a redeploy pre-pull; untested dependent pull call site; sibling without a build), fixed with red proofs, then passed. |
| S3 #764 (Claude Opus), two Codex verifies | Failed twice (Health link left the dialog open; dialog command feedback skipped), fixed with red proofs, then passed. |
| S4 #765 design, three Codex rounds | Failed three times (gate during `depends_on` waits; snapshot and per-service parity; durable acceptance; version check at send admission). Rev 4 became the authoritative spec; the maintainer decided in-memory acceptance (K-6). |
| S4bc (Claude Opus), S4d (Claude Opus), Codex verifies | Failed on two untested break-map rows and the confirmation text; tests and wording fixed, text verify passed on `15e49397`. |
| Closing review (Codex) on `fd1b8784` | Failed: rows could settle `done` after an accepted skip. Fixed in `e18baf7d`. |
| Fix verifies on `e18baf7d`, `40c9f57c`, `b362b42d`, `14c21fc3` | Each failed with skip edge cases B1–B5: an unhealthy (also paused) probe counted as verified; a one-shot confirmed during `Start` read skipped, also with a running sibling replica; reporting latency turned a known failure into a timeout; a later service failure replaced the deciding error; a late error event left a verified row `error`. Each fixed with mutation red proofs. |
| Final verify on `0da790b5` | Passed; B1–B5 closed. Its nonblocker (a sleep-ordered regression) went to #783. |

Decisions:
- Maintainer, at kickoff: K-1 mid-run control "Continue without waiting for health"; K-2 skip ends
  with success plus a warning, previous baseline and restore point stay, no new baseline; K-3
  failure named for all readers, Health link and probe line for admins; K-4 reason per row only,
  summary line as follow-up (#784).
- Maintainer, mid-run: K-5 #765 stays in M54; K-6 skip acceptance in memory only; K-7 first
  selected a "Removed" badge without the extra note and was superseded in the same turn by K-8:
  removed containers keep the grey "Stopped" badge with "Containers removed" (red is for crashed or
  aborted), so the A1 criterion was corrected without a UI change.
- Coordinator: M54 merged last after the small PRs of 2026-12-04 (READY/GO).

## Results

Hosts are the sandbox's hub-local host H, Direct agent D and Edge agent E. The hub UI was driven
in Chromium.

| Run | Package | Verdict | Cells |
| --- | --- | --- | --- |
| Candidate | `15e49397` | Not accepted: 12 of 14 PASS | A1 H/E failed only on the old "(not Stopped)" wording, corrected by K-8. |
| Delta 1 | `fd1b8784` (main up to `16aa2ac9` merged) | Accepted, 14 of 14 | A1 H/E, A2 H, A5a D/E, REG H/D/E rerun. |
| Delta 2–5 | `e18baf7d`, `40c9f57c`, `b362b42d`, `0da790b5` | Each accepted, 14 of 14 | A5a H and REG H/D/E reran each time; deltas 3–5 also repeated the A4 H admin check, with full role coverage carried from the candidate. |
| Exact main | `9901ac4f` (tree equal to `0da790b5`) | Accepted | A5a H/E, A4 H (admin), REG H/D/E rerun; other cells covered by the earlier runs. |

Matrix cells:
- A1 (#767) `down` vs `stop`, H and E, admin and assigned user.
- A2 (#767) external Compose name change before a watcher refresh, H.
- A3 (#766) image outcome for an unchanged and a new digest, H and D.
- A4 (#764) failing health check named with reason; admin Health link and probe line, H and E.
- A5a (#765) skip during the health wait, H, D and E: success with warning, row "Health wait
  skipped", containers running, `update.baseline-unavailable`, previous restore point listed.
- A5b (#765) stack update keeps its health wait and offers no skip, H.
- REG standard kit regression, H, D and E.

Exclusion: the old-agent refusal (agent contract below 30) has no sandbox cell because the kit
deploys one package to D and E; Go contract tests cover it (`TestRuntimeHealthSkipOldConnection`,
`TestHealthSkipReplacementTunnelHasNoVerdict`, `TestAgentAccessAttachesSessionAdmission`).

## Limits and follow-ups

- #782: failed-health diagnostics review notes (redaction gaps, live probe container, row cap,
  one-shot wording, lint export).
- #783: health-wait skip review notes (sleep-ordered regression, refused-request metadata writes,
  duplicate baseline helper, receipt test, web control polish).
- #784: image outcome summary line (K-4) and update pin pulls.
- `scripts/provenance.json` is at its 1,000-line size limit; the next adoption needs a split.
