# M48 stop acknowledgement and deploy progress acceptance — 2026-11-29

The accepted package is main `45f00abb4f46d3d87819a6457196ea7b69edd9c2`: the
[M48 closing PR #708](https://github.com/florianfinn/docklet-next/pull/708),
squashed from head `ee1a2a44` on top of main `094081f3`. The sandbox kit built
every package locally from the exact source.

This file records sandbox acceptance only. It is not a product release, a
published image or a production deployment.

## Integrated steps

M48 lets an operator stop a failed stack or container so it turns grey until its
next start, and makes the action dialog's deploy progress and raw output read
clearly on a phone. Design: [stop acknowledgements](../design/stop-acknowledgement.md),
[deploy progress and raw output display](../design/deploy-progress-display.md).

- #703 Stop acknowledgements: bound to one Docker start generation (container id
  plus `StartedAt` read before the operation); migration 010 rebuilds
  `runtime_stop_intents` and keeps existing rows as legacy rows converted at the
  first sample; Stop for failed stacks (header, list row menu) and containers
  (page, menu).
- #705 Deploy progress: optional `plan`/`planBuild` keys; the Build column only
  when a service can build; older runs keep five columns.
- #706 Raw output: no stream column, a short responsive time, one row per line
  with horizontal scrolling inside the output; Copy and Download unchanged.

No OpenAPI or agent protocol change. Migration 010 runs on the hub and on every
agent.

- The Claude main thread planned the milestone, implemented S1 (#703),
  integrated every step and made every correction after reviews and acceptance.
- A Codex worker drafted S2 (#705) and S3 (#706). Codex reviewed the design, S1
  and the closing fix; Claude reviewed S2 and the closing PR. The sandbox runs
  were delegated to Codex.

| Step | Review outcome |
| --- | --- |
| Plan, matrix and break map | The design review found two blockers (cleanup must not depend on Docker's clock; the hub's stack condition does not use the listing's working-directory attribution), folded into the notes before kickoff. |
| S1 #703 | Three blockers: no guard for the config-hash filter, no test for the container page's Stop, a database test still expecting migration 9. Fixed in `b2e6cf3a` with red proofs; the verify passed. |
| S2 #705 | Passed; a missing header assertion was added in `a32e7926` with a red proof. |
| S3 #706 | Green step: self-check and CI. |
| Closing integration (#708) | One blocker: unwrapped raw output widened the stack Deployments tab below the `lg` breakpoint. Fixed in `ee1a2a44`; the verify measured the page width in Chromium (390 px: 939–1009 → 390; 768 px: 1317–1387 → 768). |

Assertion-failure red proofs cover the break-map rows and every reviewed fix.

Maintainer decisions at kickoff: K-Q1 the hub's stack condition keeps its
label-only attribution (assigned users are rare); K-Q2 the stack list row menu
offers Stop with the header's rule; K-Q3 matrix K-1 to K-10 without exclusions;
K-Q4 run to merge, acceptance and record, no release or deploy.

Main-thread decisions: AUTO-1 the Stop offer uses member states and member
conditions only, so an assigned user's stack whose only failed member is a hook
without a config-hash label gets no Stop, as before; AUTO-2 K-4 stops the stack
while its service runs, because the previous package offers no Stop for a failed
stack.

## Accepted scope and method

The sandbox had the hub-local host H, one Direct agent D and one Edge agent E,
administrator and assigned-user identities, Playwright Chromium against the hub
origin at 390, 768 and 1280 px, and English and German locales.

| Cell | Behaviour |
| --- | --- |
| K-1 | D, stop mode `stop`: a failed stack offers Stop; after Stop grey; Start and crash → red |
| K-2 | E, stop mode `stop`: a stack with a running and a failed service; both grey after Stop |
| K-3 | H: a failed standalone container offers Stop on its page and in its menu; grey after Stop |
| K-4 | D: a stack stopped on the previous package stays grey after migration 010; a later crash shows red |
| K-5 | D, assigned user: a failed service and a failed hook; Stop in the user stack detail, both grey |
| K-6 | D, default stop mode `down`: a failed stack offers Stop and is listed grey afterwards |
| K-7 | D: an image-only redeploy shows four columns while pulling and after success |
| K-8 | E: a mixed stack with a building service keeps the Build column; the image service's segment is dashed |
| K-9 | D: raw output at 390 and 1280 px in English and German, Copy and Download complete; delta 1 adds the Deployments tab at 390 and 768 px |
| K-10 | A stored run from the previous package keeps five columns |

Exclusions: none.

## Results

| Run | Head | Result |
| --- | --- | --- |
| Early smoke | `b2e6cf3a` | All checks and the standard regression passed on H, D and E |
| Candidate | `b2e6cf3a` | ACCEPTED 10/10, from a baseline on the previous package |
| Delta 1 | `ee1a2a44` | ACCEPTED: K-9 in the action dialog and on the Deployments tab |
| Exact main | `45f00abb` | ACCEPTED: the tree differs from `ee1a2a44` only in the two files of `094081f3`; K-4 (upgrade from the previous package), K-1, K-7, K-9 and a dashboard remount check passed; other cells carried |

Runner faults (fixtures, timing, locators, kit resumes) were fixed inside the
runs and are documented in the run reports; product failures: none. Request
budget deviations in the standard regression were advisory only.

## Limits and follow-ups

- An assigned user's stack whose only failed member is a Compose hook without a
  config-hash label offers no Stop (maintainer decision K-Q1).
- #709 tracks the nonblocking review and acceptance notes.
