# M61 calm UI acceptance — 2026-12-14

The accepted package is main `5018b6d4714e4173f35d063d7a596f7ae7d213bf`. It is the squash of the
[M61 closing PR #865](https://github.com/florianfinn/docklet-next/pull/865) from head `7873f8d4`;
the trees are identical. The sandbox kit built every package locally from the exact source.

This file records sandbox acceptance only. It is not a product release, a published image or a
production deployment.

## Integrated steps

M61 (closing #864) covers #858 to #863. Web only: no API, schema, migration or agent contract
change. Design: [calm UI](../design/calm-ui.md).

- **Shared primitives (S0, #864).** `InfoHint` is always available, independent of the help
  preference. `TruncatedList` shows two entries and a "+N" popover that is named, height-bounded,
  scrollable and focused on open. `PageHeader` gains an info and scope mode.
- **Stack page (S1, #858).** One approval line per shared variable with a per-variable switch that
  prepares one editor draft. Conflicting or incomplete shared writes show a disabled conflict row.
- **Run view and action center (S2, #859).** One status block with per-service stages, a
  travelling bar and Request cancel; no Refresh run on settled confirmed runs. Action center lines
  are expandable and topic-coloured, with "x of y checked" and a processed bar. Failed raw output
  starts collapsed when the Docker message shows a mapped specific reason (K-1) in the focus run
  window, the Deployments history and the action center body; a named service failure counts as
  such a reason only in the focus run window and the Deployments history, which show the names
  (AUTO-5). Timeline and console keep failed output open.
- **Dashboard (S3, #860).** A crashed container is named in the headline and counted in Problems
  and the red ring segment. Empty widgets collapse to one row in view mode.
- **Lists and secondary pages (S4, #861).** Port lists use `TruncatedList`; a stopped stack shows a
  quiet dash. Security has one empty state with Scan now when every host read fails, with the
  known image rows in one disclosure. Hosts technical details start collapsed. The update dialog
  shows each service's strategy read-only with an "Edit in Compose editor" link.
- **Container update state (S5, #862).** A Compose container without its own observation shows its
  stack service's check, marked "Stack check", under strict owner, membership, reference, platform
  and time rules.
- **Redeploy confirmation (S6, #863).** Pull & Redeploy asks first and rechecks the rendered and
  cached stack, capability and drift on confirm. Cancel and Escape return focus to the button, or
  to the stack header when the button became disabled while open. The all-hosts check shows "Check
  started" with "Show run".

Roles:
- The Claude main thread planned the milestone, wrote the design note, implemented S0, S3, S5 and
  S6, integrated every step and wrote every review and acceptance fix.
- Codex workers implemented S1, S2 and S4. Codex ran the scouts, the design review, the S3 and S5
  reviews, the closing review with its verifies, and every sandbox run.
- Claude ran the S1 and S2 reviews.

| Review | Outcome |
| --- | --- |
| Design review | Blockers DR1–DR9 folded into the design note before the kickoff questions. |
| S1 | Failed: the switch could write only half of a shared variable. Fixed with red proofs (yellow, no verify). |
| S2 | Failed: failed output default and an unknown-plan progress bar. Fixed with red proofs. |
| S3 | Failed (R1–R9): runtime-failure counting did not match the ring and empty-widget rules. Fixed with red proofs; AUTO-4. |
| S5 | Failed (R1–R6): the join claimed more identity than the stack page proves. Narrowed with red proofs; AUTO-3. |
| Closing review on `aab45f2e` | Failed with C1–C5: Security hid retained image diagnostics, long "+N" lists could leave the viewport, the confirmation lost focus and checked only the rendered stack, and ARM platform aliases were missed. Fixed in `241764dc`. |
| Closing verifies | Verify 1 found V1–V5 (popover name, disabled-opener focus, cached capability, late-drift test depth, case order of ARM aliases). `6a0ece74` resolved V1–V3 and V5 and partly addressed V4; Verify 2 failed on V4 only. An HTTP-path test followed in `e43393fa`, where Verify 3 passed. A test-only lint fix (how the test triggers the refresh and waits for the rendered drift) passed an independent re-check at `7873f8d4`. |

Decisions:
- Maintainer (2026-12-14): D-pre-1 per-variable approval as a switch; D-pre-2 keep the update
  version colour scale, a failed check no longer colours the count; D-pre-3 confirm only Pull &
  Redeploy, the all-hosts check gets visible feedback; D-pre-4 #862 belongs to M61. K-1 failed raw
  output collapsed when a specific reason is visible, open otherwise; K-2 update strategy read-only
  with an editor link; K-3 approvals (branch, PR, merge, sandbox, record, follow-ups; no
  deployment); K-4 release 1.19.0 after acceptance on exact main.
- Main thread: AUTO-1 lists keep three entries in full; AUTO-2 "Show run" opens the admitted run in
  the run window; AUTO-3 the narrowed container join; AUTO-4 runtime failures count only containers
  the ring draws; AUTO-5 a named service failure counts as a specific reason only on surfaces that
  show it.

## Results

Hosts are the sandbox's hub-local host H, Direct agent D and Edge agent E. The hub UI was driven in
Chromium on desktop (1440 px) and phone (390 px) viewports.

| Run | Package | Verdict | Cells |
| --- | --- | --- | --- |
| Candidate 1 | `e019ccf1` | Not accepted | Runner and kit faults before the matrix (stopped REG fixture, REG not confirming the new dialog); no product finding. |
| Candidate 2 | `8e9c6110` | Not accepted | All cells passed (A1 H/E, A2 D, A4 H, A5 H/D, A6 H, A7a H/E, A7b H/D, A7c H, A8 H, REG H/D/E) except A3 on H and E: a confirmed unhealthy failure named the service but left raw output open (K-1). |
| Delta 1 | `aab45f2e` | Accepted | A3 on H and E, A4 on H, REG on H, D and E passed. |
| Delta 2 | `241764dc` | Accepted | A7a on H and E, A7b, A7c and A8 on H, REG on H, D and E passed. |
| Delta 3 | `e43393fa` | Accepted | A7a and A8 on H, REG on H, D and E passed. |
| Exact main | `5018b6d4` | Accepted | U1 upgrade from v1.18.0 on H, D and E, A8 and A3 witnesses on H, REG on H, D and E passed; served bundles matched the build and Delta 3. |

Matrix cells:
- A1 one approval line per shared variable with distinct targets and one shared switch draft.
- A2 a pending update next to a failed check keeps its badge out of the failure tone.
- A3 run window running, completed and failed, with travelling bar, Request cancel, no refresh on
  settled confirmed runs and collapsed raw output behind a named unhealthy failure.
- A4 Deployments shows the same status block without runtime controls.
- A5 action center lines, topic colours, expandable lines and a partial check with processed bar.
- A6 a crashed standalone container in headline, Problems and red ring; one-row empty widgets.
- A7a four ports show two plus "+2"; a stopped stack shows a dash. A7b a stack-only check supplies
  the Compose container state. A7c the Security empty state, collapsed technical details and the
  read-only strategy with editor link.
- A8 Pull & Redeploy confirmation (cancel sends nothing, confirm one run) and the all-hosts check
  linking its admitted run.
- U1 after upgrading from v1.18.0 the hub and agents are healthy, project entries and persistent
  containers keep their identities, and the agents report contract 33 (32 on v1.18.0; the change
  came with #855 before M61). REG standard kit regression.

Automated bindings (CI on the merged head): the break-map tests B1–B6, the container
service-update join including platform aliases, the late-drift handoff through the real HTTP
adapter, the shared primitives, and the catalogue parity tests. Red proofs were recorded locally for
the break-map guards and every review fix; the named mutations "drop truncated rows" (B2.1) and
"order-dependent grouping" (B2.3) have passing assertions but no recorded red run yet (#866 N1).

## Limits and follow-ups

- Exclusion E1 applied to A5 fleet grouping only: the activity reads on H and D found no
  `system.update-all` run with children; the automated B2.3 tests cover it. E2 was not needed.
- The sandbox hosts are linux/amd64, so A7b exercised only the amd64 platform join; ARM aliases are
  covered by tests.
- Candidate 1 stopped at fixture discovery before any browser smoke gesture. Candidate 2 and
  Deltas 1–3 passed smoke with a corrected or replayed observer (the short "Not scanned" Security
  state, an open desktop sidebar); exact main passed smoke with the corrected observer in its kit
  run.
- Nonblockers from the step and closing reviews are collected in #866, including a backend image
  identity for the container join and an orphan Compose group in the fleet ring.
