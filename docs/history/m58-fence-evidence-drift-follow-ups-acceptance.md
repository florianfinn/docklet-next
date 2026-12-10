# M58 update fence evidence and drift follow-ups acceptance — 2026-12-10

The accepted package is main `f2881449d85e90aed8a195697ffb4565f398d136`. It is the squash of the
[M58 closing PR #828](https://github.com/florianfinn/docklet-next/pull/828) from head `c21a00db`;
the trees are identical. The sandbox kit built every package locally from the exact source.

This file records sandbox acceptance only. It is not a product release, a published image or a
production deployment.

## Integrated steps

M58 (closing #827) covers #824 and #825 items 3, 5–19. Agent contract stays 31; no database
migration.

- **Install-fence evidence (#824, S1).** A connected test holds a real registry-backed stack
  check after it captured the running image while a verified stack update, prepared through the
  production entry, installs the candidate; the late save keeps the acknowledged row and a fresh
  check reports current, on the classic and containerd stores. Tests pin that pull
  acknowledgements and the failed observation without a local identity keep an acknowledged
  stack row. Design: [install fence](../design/update-check-install-fence.md) rows 18–23.
- **Version update (#825 item 19, S1 and acceptance fix).** The update acknowledgement stores the
  deployed definition's policy key, repository and tag.
- **Drift backend (#825 items 3, 6–11, S2).** One container list and one Compose owner read per
  list or detail request for the drift observation; cancellations stay cancellations; the
  selection-scope error becomes a typed refusal while project and Compose errors keep their
  meaning; an explicit `never` Redeploy uses local images only; the run record test tells the
  producer's record from the fallback.
- **Web (#825 items 5, 12–18, S3).** Drift badge in the stack list Updates column next to update
  information; Settings › Updates reads once per update operation; drift confirmations merge per
  stack; parameterised coded frames show the producer's text; a StacksPage bulk drift gesture
  test; specific provenance entries.
- **Withdrawn: lifecycle drift scope (#825 item 1).** The lifecycle baseline gate compares every
  service's running image, so the narrower drift scope never let an update through and replaced
  the specific refusal with a vaguer one (maintainer decision K-8).

Roles:
- The Claude main thread planned the milestone, wrote the design note, implemented S1, every
  review and acceptance fix, and integrated the worker steps.
- Codex workers implemented S2 and S3.
- Each step was reviewed by the other provider. Codex ran the design review, the S1 review and
  verify, the acceptance-fix review and all sandbox runs; Claude reviewed S2 and the closing range.

| Review | Outcome |
| --- | --- |
| Design review (Codex) | Failed with four blockers (legacy pull path not reachable for acknowledged rows, connected fixture and hold point, D10 guard matrix, executable acceptance matrix); folded in before the kickoff questions. |
| S1 (Codex) | Failed: the connected test bypassed the update preflight; containerd case missing. Fixed; verify passed. |
| S2 (Claude) | Failed: project and Compose errors mapped to update codes; restart dependents checked against a shared image anchor. Fixed with red proofs. |
| Closing review (Claude) on `49b5bb18` | Passed; six nonblockers. |
| Acceptance fixes (Codex) on `c21a00db` | Passed. |

Decisions:
- Maintainer (2026-12-10): scope (#825 items 2 and 4 out), explicit `never` skips the Redeploy
  pull, drift badge next to update information, #824 as tests only, matrix and exclusion rule
  none; K-8 withdraw D10 after the candidate run.
- Main thread: AUTO-1 the drift observation memo stays within the drift step's files (one list
  per request for drift; sharing the listing snapshot is out of scope).

## Results

Hosts are the sandbox's hub-local host H, Direct agent D and Edge agent E. The hub UI was driven
in Chromium.

| Run | Package | Verdict | Cells |
| --- | --- | --- | --- |
| Baseline | main `95b0dbeb` (served `87579af0`, same code) | Feasibility | V1 unknown after a version update (H, D, E); L1 refused with `compose.image-drift`; C1 Not checked; N1 registry traffic with `never`; B1 passed. |
| Candidate | `49b5bb18` | Not accepted | C1, N1 H/D, U1 H/D/E, B1 and REG 18/18 passed; V1 failed (web Not checked, row kept the old tag); L1 failed (`update.baseline-unavailable`). |
| Delta 1 | `c21a00db` | Not accepted | V1 H/D/E and L1 passed; REG D/E passed; REG H failed once in the update case (the running check toast covered the install button for the 15 s click timeout). |
| Delta 2 | `c21a00db` | Accepted | REG H passed all six cases; the check took about 2 s. |
| Exact main | `f2881449` | Accepted | REG H/D/E 18/18 and V1 H passed; served bundle matched the build; fixtures kept. |

Matrix cells:
- V1 version update: immediately after settlement the stack summary, service row and web read
  current; a fresh check stays current (H, D, E).
- L1 (after K-8) an update of a service whose dependency drifted is refused with
  `compose.image-drift`, nothing is recreated; whole-stack redeploy asks for drift consent.
- C1 the drift badge replaces Not checked and sits next to update information.
- N1 a Redeploy with explicit `never` sends no registry request and keeps the local image;
  a default-policy control pulls (H, D).
- U1 M57 regression: no update offered after a held check overlapped a verified update; fresh
  check current (H, D, E); bound to the connected test.
- B1 M57 regression of bulk drift confirmations.
- REG standard kit regression.

Automated bindings (CI on the merged head): install-fence rows 18–23, the drift guard error and
cancellation tests, the never/default/build pull tests, the run record test, the settings,
drift dialog, coded-frame and StacksPage web tests.

## Limits and follow-ups

- The connected containerd case uses a single-platform image; an index whose ID differs from the
  platform manifest is covered by the registry-backed observation test.
- CI on `49b5bb18` failed once on the flaky
  `TestRuntimeHeldRecoveryHealthTickDirectEdgeAgentRestart/edge/reconnect-failed` (#829); the
  rerun passed.
- #825 stays open for items 1 (with the K-8 finding), 2 and 4.
