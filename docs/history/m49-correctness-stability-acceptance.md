# M49 correctness and test stability acceptance — 2026-11-30

The accepted package is main `7dc570cce82758446a1e944ed1a6b692bc1b5379`: the
[M49 closing PR #723](https://github.com/florianfinn/docklet-next/pull/723),
squashed from head `18851e0b` on top of main `a8f5d94a`. Its tree equals the
tested head. The sandbox kit built every package locally from the exact source.

This file records sandbox acceptance only. It is not a product release, a
published image or a production deployment.

## Integrated steps

M49 fixes five correctness defects (#647, #552, #657, #684, #618) and synchronises four flaky tests. Design:
[image update identity](../design/images-updates-identity.md),
[proxy module](../design/proxy-module.md), [compatibility](../compatibility.md).

- #647 Shared-index (containerd) update observations reach only consumers
  proven on the observed platform. A consumer without proof gets no result,
  which never counts as checked. Each runtime-only service gets its own update
  envelope.
- #552 Deploy, redeploy, service update and image lifecycle refuse with
  `compose.env-attribution-unavailable` when the container listing for recorded
  env files fails. The Traefik resolver refuses with `agent-unavailable` before
  any write. This adds agent contract 27; the minimum agent contract stays 18.
- #657 Recorded-input recovery keeps the live mode of existing files.
- #684 Deleting a Traefik route also removes its dedicated service, and the file
  when it is empty. This applies only to files unchanged since Docklet last
  verified them. The delete stages its load marker apart from the rollback file.
- #618 The security overview counts reported findings, the fixable tile, the
  top list and the risk gauge over the same readable images as the severity
  tiles.
- #660, #716, #719 and #645 now wait on the real effect instead of fixed sleeps
  or short default timeouts.

No migration. The agent protocol change is additive (contract 27).

- The Claude main thread planned the milestone, implemented S1 (#647),
  integrated every step and made every correction after reviews and acceptance.
- Codex workers drafted S2 (#552, #657), S3 (#684) and S4/S5 (#618 and the
  flaky tests).
- Codex reviewed the design, S1, the closing PR and the acceptance fix. Claude
  reviewed S2, S3 and S4/S5.
- The sandbox runs were delegated to Codex.

| Step | Review outcome |
| --- | --- |
| Plan, matrix and break maps | The design review found five blockers, folded into the design notes before kickoff. |
| S1 #647 | The review found three blockers: an unproven base update was kept; a configured platform edit merged another platform's runtime result; builder and transport evidence was missing. Fixed in `71184ec9`. Verify 1 then found an order-dependent replica loss, fixed in `768c5a20`. Verify 2 passed. |
| S2 #552, #657 | The review found one blocker: the Traefik resolver swallowed a listing failure. Fixed in `27218e5d`; the verify passed. |
| S3 #684 | The review found two blockers: pruning from the top removed a sibling router and the file; services named by other definitions were not counted. Fixed in `648f465e`; the verify passed. |
| S4/S5 | Passed. |
| Closing integration (#723) | The review found one blocker, an inaccurate PR text claim, which was corrected; the verify passed. |
| Acceptance fix (#684) | The review found one blocker: recovery of a delete interrupted while staging its marker had no test. Added in `18851e0b`; the verify passed. |

Each break-map row and every reviewed fix has an assertion-failure red proof.

Maintainer decisions at kickoff:

- K-1: #552 refuses.
- K-2: #657 keeps the live mode.
- K-3: #684 removes the dedicated service and the emptied file of verified files.
- K-4: #508 is out of scope.
- K-5: the matrix and its exclusions below.

Maintainer decisions during acceptance:

- K-6 (C647): adapted gestures. The runtime-only stack is checked through the update view and the API, the manual check uses a standalone arm64 container, and "Check failed" counts as not up to date.
- K-7 (C618): the witness is the security page's own network responses.
- K-8 (C647): the runtime-only Updates view part is excluded because main has no such view. A manual check that answers 503 `update.check-unavailable` counts as never current.

Main-thread decisions:

- AUTO-1 fixes the producer of image-level rows instead of resolving the daemon default per request.
- AUTO-1b refuses the updater's image-level fallback only for a known differing platform.
- AUTO-2 introduces contract 27.
- AUTO-3 merges the early smoke into the candidate run, because the sandbox was held by M50.

## Accepted scope and method

The sandbox had the hub-local host H, one Direct agent D and one Edge agent E.
Browser checks used Playwright Chromium against the public sandbox origin. Each
platform test used a multi-platform BusyBox index (linux/amd64 and linux/arm64)
in the kit registry under one reference.

| Cell | Behaviour |
| --- | --- |
| C647-1 | H: runtime-only and tracked stacks with an amd64 service and an arm64 service on the same reference. After a check, each service shows its own state and arm64 is never up to date |
| C647-2 | D: the runtime-only case on Direct; the manual check of a standalone arm64 container is never current |
| C552-2 | D, E: a stack started with an env file keeps its env-file label and recorded values through deploy and redeploy |
| C618-1 | E stopped with stored findings: tiles, Reported, Fixable and the top list count the same image set, also in a recovery overlap |
| C684-1 | D, real Traefik 3.7 file provider: dedicated file delete verified; shared service, foreign file and externally edited file keep their service; a cross-file route is refused with no writes |
| T1 | Local repeats of #660 (20), #716 and #719 (50 each) under parallel load and #645 (20) |
| REG | Standard regression on H, D and E |

Exclusions:

- C552-1 (refusal on a real listing failure): the kit has no fault method in the agent's Docker access path. In-process workflow tests on the local, Direct and Edge paths pass instead.
- C657-1 (recovery of a non-owner group-writable file): the kit has no mid-recovery failure or non-owner hub user. A unit test on the real file system passes instead.
- C647 runtime-only Updates view (K-8): the API evidence and the web mapping test stand in.

## Results

| Run | Head | Result |
| --- | --- | --- |
| Candidate | `807ba4a8` | NOT ACCEPTED. C684-1: the dedicated delete stayed observing because the marker collided with the rollback file. C647 and C618 gestures did not match the product, which led to K-6 and K-7. C552-2, T1 and REG passed |
| Delta 1 | `114bcabc` | NOT ACCEPTED: C684-1, C618-1 (including a reproduced recovery overlap) and REG on H, D and E passed. C647 failed only on the absent runtime-only Updates view and the manual check (503 `update.check-unavailable`, later 404 `update.target-not-found`), which led to K-8 |
| Delta 2 | `18851e0b` | ACCEPTED. C647-2 manual check: arm64 answers 503 `update.check-unavailable`, amd64 answers its own result. Delta 1's later 404 came from an abbreviated container ID that the target lookup does not resolve (#724). Other cells carried |
| Exact main | `7dc570cc` | ACCEPTED: the tree equals `18851e0b`. Deploy, smoke (21/21) and REG on H, D and E passed, as did C684-1 (dedicated delete behind the fallback), C647-2 (standalone manual check) and the C647 API on H. Other cells carried |

Runner faults (fixtures, locators, kit resumes) were fixed inside the runs and
are documented in the run reports. One product failure was found in acceptance:
the #684 marker collision, fixed in `114bcabc`.

## Limits and follow-ups

- Image update rows that an earlier release overwrote with another platform's
  check keep that platform until the next check rewrites them.
- Older agents keep the earlier fallback on a listing failure until they are
  upgraded to contract 27.
- #724 tracks the nonblocking review and acceptance notes, including the
  runtime-only Updates view and a 200 `unknown` result for the manual check.
