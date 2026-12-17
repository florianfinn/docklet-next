# M62 everyday polish acceptance — 2026-12-17

The accepted package is main `6a588f321d2d3f19b653861bf9a03ecb749ab649`. It is the squash of the
[M62 closing PR #887](https://github.com/florianfinn/docklet-next/pull/887) from head `94b9c89b`;
the trees are identical. The sandbox kit built every package locally from the exact source.

This file records sandbox acceptance only. It is not a product release, a published image or a
production deployment.

## Integrated steps

M62 (closing #883) covers #483, #475, #646, #866 and four #880 items. Web only: no API, schema,
migration or agent contract change. Design: [everyday polish](../design/everyday-polish.md).

- **Deep link after local sign-in (S1, #483).** Local sign-in returns to the requested in-app
  location with query and hash, also after a session expires. Only router state supplies the
  target. These fall back to the dashboard:
  - network paths, also after dot segments resolve;
  - backslashes and control characters;
  - the sign-in and setup pages in any case or percent encoding.

  `none` and `proxy` modes, setup and the pending password change keep their routes.
- **Every time in the hub zone (S2, #475, #880).** A shared `HubIntlProvider` gives the central
  date formatter the hub zone during render. These follow the hub zone:
  - hub backups and backup checks;
  - logs, pattern mode and disruptions;
  - Deployments and history axes;
  - security scan days.

  Pattern-mode ranges convert like schedules and keep applied UTC ranges. The default restore
  volume name uses the hub day (AUTO-1).
- **Disruptions and health deep link (S3, #880).** "Container no longer exists" needs a current
  inventory answer from the host. A pending host shows that its inventory is still loading. A
  failed, stale or offline host shows that its inventory is unavailable. A health deep link keeps
  the target row centred while the tab settles, for up to 10 s, until the user scrolls. A missing
  history strip is explained.
- **Run, action center and dashboard (S4, #866, #880).** Busy and cancelling refusals have short
  headlines and show the sentence once, for persisted runs and for live 409 command refusals. Other
  changes:
  - the action center keeps a manual collapse across tab switches, and a hidden tab starts no
    detail reads;
  - a neutral restore-point hint, a deploy hint only for running deploys, a muted cancelled reason
    and an explained empty update card;
  - unused legend keys are removed;
  - Compose containers without a Docklet stack form their own fleet ring group (K-2).
- **Fit view (S5, #646).** Lists measure again after a web font loads, even when the table was
  already chosen. A fit-key change always starts from the widest view.

Roles:
- The Claude main thread planned the milestone, wrote the design note, implemented S1 and S5,
  integrated every step and wrote every review and acceptance fix.
- Codex workers implemented S2+S3 and S4. Codex ran the design review, the S1+S5 review and verify,
  the acceptance-fix review, the closing review and verify, and every sandbox run.
- Claude ran the S2+S3 and S4 reviews.

| Review | Outcome |
| --- | --- |
| Design review | CHANGES (DR1–DR4): inventory answer as proof of absence, settled deep-link scroll, the zone bridge contract and matrix wording. Folded into the note before the kickoff questions. |
| S1+S5 | Failed. R1: a return target whose dot segments resolved to a network path; fixed with a red proof. R2: the real-component reproduction for #646 was missing; resolved by the real overview-table attempt, which also passed on the earlier main (the defect reproduces only in the hook path that SecurityTable uses, guarded by the hook test). Verify passed. |
| S4 | Passed. Its recommended nonblocker (a hidden actions tab kept detail reads) was fixed with a red proof. |
| S2+S3 | Passed. Cheap nonblockers fixed (test zone, test hygiene, restore name by the hub day). |
| Acceptance fix (A5) | Passed. |
| Closing review on `6a5d7684` | Passed with one nonblocker, C1: the X4 rationale was too broad. Fixed in documentation; verify passed at `94b9c89b`. |

Decisions:
- **Maintainer, kickoff 2026-12-16:**
  - K-1: every app time uses the hub zone.
  - K-2: an orphan Compose fleet ring group.
  - K-3: the backend checked-image identity from #866 is not planned.
  - K-4: approvals (branch, PR, merge, sandbox, record, follow-ups) and release 1.20.0 after
    acceptance on exact main; no deployment.
- **Maintainer, during acceptance:**
  - X2 applied to the A3 loading text.
  - X4 added for the A6 cancelled reason.
- **Main thread:** AUTO-1, the restore volume name by the hub day.

## Results

Hosts are the sandbox's hub-local host H, Direct agent D and Edge agent E. The hub UI was driven in
Chromium on desktop (1440 px) and phone (390 px) viewports. A baseline run on main `482ab8ad`
witnessed every method and the defects before the change.

| Run | Package | Verdict | Cells |
| --- | --- | --- | --- |
| Candidate 1 | `d3fc7564` | Not accepted | Runner fault in the smoke gate (a saved collapsed sidebar); no cell ran. |
| Candidate 2 | `d3fc7564` | Not accepted | Passed: A1 on H, A2 on H, A3 on H and E, A4 on E, A7 on H, REG on H, D and E. A5 on H failed: a live `run.busy` refusal toasted the full sentence as its title (fixed in `88cd8729`). A6 on H and D passed except the cancelled-reason part, which had no reason-bearing producer (X4). |
| Delta 1 | `6a5d7684` | Not accepted | A5 and REG on H passed; the CI full-test job for the head did not finish, so the automated evidence was missing. |
| Delta 2 | `94b9c89b` (package as Delta 1) | Accepted | Automated evidence for X2–X4 recorded from the full-test log; documentation-only difference confirmed. |
| Exact main | `6a588f32` | Accepted | Tree equality with `94b9c89b`, smoke and REG on H, D and E, and spot checks of A1, A2, A3, A5, A6 and A7 passed. |

Matrix cells:
- A1: admin and simple-user deep links survive sign-in; direct sign-in opens the dashboard; session
  expiry returns to the page.
- A2: displayed times equal the hub-zone conversion of the API instants (zone differs from the
  browser).
- A3: with the Edge agent offline, the participant shows that its inventory is unavailable; the
  name links again once the agent returns.
- A4: a health deep link to the second service on a phone ends with the row in view; the
  no-container and all-nodata texts show.
- A5: a live busy refusal shows the short title and the sentence once.
- A6: collapse survives a tab switch; the restore-point hint and the empty update card show; a
  crashed orphan Compose container is drawn and counted, a stopped one stays grey.
- A7: the views fit at 1440 and 390 px, after a resize, a reload and late web fonts.
- REG: the standard kit regression.

Automated bindings (CI on the merged head): the break-map tests B1–B5 with recorded red proofs, plus:
- B3.1 `inventory-state.test.tsx` (X2);
- B3.4 `health-tab.test.tsx` and `service-health.test.tsx` (X3);
- B4.1 `refusal-surfaces.test.tsx` (X3);
- the N7 cancelled-reason test in `follow-ups.test.tsx` (X4).

## Limits and follow-ups

- Exclusions applied:
  - X2: the loading text on a selected participant; the held inventory and the offline variant
    were witnessed.
  - X3: persisted refusals and a nameless live service.
  - X4: the cancelled reason. The ordinary cancellation paths clear the error text; only a remote
    run cancelled before dispatch stores one.
  - X1 was not triggered.
- The kit smoke assertion on the Security text length still expects the pre-M61 empty state.
  Candidate 2, Delta 1 and exact main used the corrected assertion from the kit run.
- CI: the full-test job ran close to its 40-minute limit before M62 (28–39 minutes on recent main
  pushes). On the M62 heads it either was superseded by a newer push or reached the limit without a
  test failure. Re-runs passed:
  - PR run 50057924300, attempt 2;
  - main run 50072006021, attempt 2.

  A separate change raises the limit.
- The remaining review nonblocker with user effect is listed in #880: the health deep-link
  stabilisation does not yet treat dragging the scrollbar as user intent.
