# M55 security overview to action acceptance — 2026-12-08

The accepted package is main `c3ca4565760dfc211a2ecc1d5a178847bcae6443`. It is the squash of the
[M55 closing PR #811](https://github.com/florianfinn/docklet-next/pull/811) from head `b611a21f`
on top of main `ce76f788`. It differs from the candidate package `5086c25b` only by one test
file. The sandbox kit built every package locally from the exact source.

This file records sandbox acceptance only. It is not a product release, a published image or a
production deployment.

## Integrated steps

M55 (closing #810) covers #806, #807, #808 and #809. It changes the web client only: no API,
agent-hub contract (stays 30) or database migration.

- **Workload links (#807).** Scanned images list every workload that uses them: a Docklet stack
  (all its containers on that host) or any other container, with Compose project and service as
  display only. The per-image overview list renders them as link chips to the stack or container
  page; digest-only images get a readable label. The findings scope lives in the URL
  (`scope=image:…`, `stack:…`, `container:…`).
- **Overview status (#806).** The saturating 0–100 risk gauge is replaced by "x of N running
  workloads need an update with a fix for critical or exploited vulnerabilities" with a segmented
  bar and a ranked "Fix first" list (known exploited first within urgent). Actions: "Open update"
  for an inventory-known update, otherwise "Check for updates" with the existing owners' methods
  and gates, no check for containers of Compose projects Docklet does not manage, and "Findings"
  for all images of the workload. Unscanned and partly scanned workloads are named.
- **Finding links (#808).** Findings show their workloads as chips; the image opens the findings
  of that image (decision K1); phone cards use two columns.
- **Advisory occurrences (#809).** Stack › container chips, one compact status line, actions as
  buttons and an image link, in the advisory sheet and on the advisory page.

Roles:
- The Claude main thread planned the milestone, wrote the design note, implemented S1 (#807), the
  S2 review follow-ups (AUTO-1) and every review fix, and integrated the worker steps.
- Codex workers implemented S2 (#806) and S3/S4 (#808, #809).
- Each step was reviewed by the other provider. Codex ran the design review, the closing review,
  the fix verify and all sandbox runs.

| Review | Outcome |
| --- | --- |
| Design review (Codex) | Failed: generic update check without a live implementation, image link destination, acceptance fixtures. Folded into the design note before the kickoff questions. |
| S1 #807 (Codex) | Failed: two stacks sharing an image untested. Test added with a red proof. |
| S2 #806 (Claude Opus) | Passed; four nonblocking notes applied by the main thread (AUTO-1) with red proofs. |
| S3 #808 + S4 #809 (Claude Opus) | Passed; nonblocking presentation notes moved to #812 (AUTO-2). |
| Closing review (Codex) on `5086c25b` | Failed: consumer shapes not tested through the HTTP security producer (same class as S1). Fixed in `b611a21f` with three producer mutations. |
| Fix verify (Codex) on `b611a21f` | Passed. |

Decisions:
- Maintainer: D1 overview variant A (workloads by worst finding with a fix, "Fix first" list,
  mockup approved); K1 image links open the findings of that image, not the Images tab; K2 the run
  may merge after acceptance, no release and no deployment.
- Main thread (posted on #810): counting rules (running members, completed scans, unique
  occurrences, known exploited first); "Open update" never claims a fix; no check for foreign
  Compose containers; AUTO-1 review follow-ups. The S3/S4 review's presentation notes were left
  out of the accepted package and filed as #812 (AUTO-2).

## Results

Hosts are the sandbox's hub-local host H, Direct agent D and Edge agent E, with real scanner data.
The hub UI was driven in Chromium.

| Run | Package | Verdict | Cells |
| --- | --- | --- | --- |
| Candidate | `5086c25b` | Accepted | A1–A7 and REG on H/D/E; exclusion X1 not used. |
| Exact main | `c3ca4565` (differs from `5086c25b` by one test file) | Accepted | REG H/D/E, A1 H (oracle 28 of 41), reduced A4 H, A5 H/D and A6 H at 375 px rerun; A2, A3, A7 and the rest covered by the candidate on identical product code. |

Matrix cells:
- A1 headline "x of N" equals an independent oracle from API data (28 of 38), x < N.
- A2 stopping a standalone urgent workload lowers x by one; restart restores it.
- A3 updating a stack through the product and rescanning moves it out of the urgent tier.
- A4 "Fix first" ranking against the oracle, expansion, update navigation, stack and standalone
  checks, no check for a foreign Compose container, workload findings scope after reload.
- A5 per-image chips: Docklet stack (replicas once), foreign Compose, standalone, Direct target,
  unused digest-only image.
- A6 finding chips and image link; advisory sheet and page at 375 and 1440 px, dark and light.
- A7 English and German without raw keys or ICU syntax.
- REG standard kit regression.

## Limits and follow-ups

- #812: advisory status line source and separator, grouped stack actions, dead catalogue keys,
  proof-line guard.
- Acceptance used the kit's vulnerable fixture images; the intelligence data available offline
  contained known exploited findings, so the known-exploited ranking ran on real data.
