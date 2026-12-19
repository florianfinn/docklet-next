# M63 update and deploy clarity acceptance — 2026-12-19

The accepted package is main `81a2f8000472b4b79a837797ef061ff06e390920`. It is the squash of the
[M63 closing PR #892](https://github.com/florianfinn/docklet-next/pull/892) from head `41fdae66`;
the trees are identical. The sandbox kit built every package locally from the exact source.

This file records sandbox acceptance only. It is not a product release, a published image or a
production deployment.

## Integrated steps

M63 (closing #884) covers #871, #874, #515 and four #880 items. Agent contract 33 → 34, hub-first;
the v33 fingerprint stays accepted for agents and modules. No migration. Design:
[update and deploy clarity](../design/update-deploy-clarity.md).

- **Contract 34 (S0).** The optional preparation key and progress types, the activity code
  `update.self-unsupported-layout` and the hub-only minimum-age reasons young, unknown and agent.
- **Check progress while an update prepares (S1, #871).** While the start request is pending, the
  update dialog lists the selected services with their check state. The record lives in memory on
  the host that runs the preflight and is bound to environment, project, actor and agent
  registration. Direct and Edge hosts serve it through a new agent route (Edge command
  `runtime.resolve_progress`). Only the service whose own lookup failed is marked failed. Agents
  below contract 34 keep the general text.
- **Download progress per service (S2, #874).** Pin pulls track layers per service and attempt. A
  cached pin shows the new image without invented progress; a failed attempt shows no completed
  download.
- **Named self-update layout refusal (S3, #515).** A literal hub `image:` ends with
  `update.self-unsupported-layout` in the run, the settings card and the overlay. Until the hub
  container is recreated, the card shows a hint instead of the button, with the conditional
  `image: ${HUB_IMAGE:-<current image reference>}` line and the guide link.
- **YAML anchors outside the edit path (S4, #880).** Anchors, aliases and merge keys elsewhere in
  a Compose file no longer block in-place image updates; only the image value is rewritten and a
  scratch reparse checks the result. Shared or ambiguous image paths, and alias keys that resolve to
  `extends` or `include`, are refused for that service.
- **Stack-root project-name hint (S5, #880).** When a stack root selects a Compose file in a
  subfolder and its containers run under a different Compose project name, the stack shows a
  factual hint with the remedy (`name:` or `COMPOSE_PROJECT_NAME`) and says to stop the observed
  project first. Attribution is unchanged.
- **Update everything after an ambiguous reply (S6, #880).** A lost start reply keeps the control
  disabled for up to 60 s while the tab looks for its own plan; there is still one POST. A failed
  registry lookup for an agent retries within the same five-minute budget as a busy host.
- **Minimum image age (S7, #880).** Scheduled updates name the young, unknown-age or old-agent
  cause where the hub has evidence. An invalid stored minimum age no longer breaks Settings ›
  Updates.

Roles:
- The Claude main thread planned the milestone, wrote the design note and S0, integrated every step
  and wrote every review, acceptance and closing fix.
- Codex workers implemented S2, S3, S4, S5, S6 and S7; a Claude worker implemented S1. Codex ran
  the design review and the baseline run.
- Claude ran the step reviews, the candidate, delta and exact-main runs and, as the maintainer's
  fallback after the Codex usage limit, S4 verify 1, the S1 review, the acceptance-fix review and
  the closing review and verify.

| Review | Outcome |
| --- | --- |
| Design review | CHANGES (DR1–DR10): attempt key and record binding, per-service events, the kept v33 fingerprint, rows by service and attempt, the layout code path, the edit-path rule, a factual hint, the 60 s recovery and the minimum-age evidence rule. Folded into the note before the kickoff questions. |
| S2, S5, S6, S7 | Passed. Cheap nonblockers fixed (S6-R1 reread after a failed start, S7-R1 documentation). |
| S3 | Failed. R1: the image line sounded certain for a code with several causes; fixed with conditional wording and a red proof. |
| S4 (red) | Failed. R1: an alias key resolving to `extends` slipped the include/extends check. R2: the refusal remedy named one cause. Both fixed with red proofs; verify 1 passed. |
| S1 (red) | Passed. Nonblockers R2, R4 and R5 fixed. |
| Acceptance fix (A3b) | Passed. |
| Closing review on `f311f93c` | Passed with three nonblockers. C-1 (design note wording) and C-3 (the stack-root hint now says to stop the observed project first) fixed; verify passed at `41fdae66`. |

Decisions:
- **Maintainer, kickoff 2026-12-18:**
  - K-1: check progress in the update dialog.
  - K-2: a factual hint on the stack; attribution unchanged.
  - K-3: a hint instead of the button after a layout refusal, including the `${HUB_IMAGE}` line.
  - K-4: approvals (branch, PR, merge, sandbox, record, follow-ups) and release 1.21.0 after
    acceptance on exact main; no deployment.
- **Main thread:** AUTO-1, a placeholder for the current image reference in that line, because no
  read carries the running repository.

## Results

Hosts are the sandbox's hub-local host H, Direct agent D and Edge agent E. The hub UI was driven in
Chromium. A baseline run on main `b4cdeb47` tried every method and reproduced the shared-pin defect
(A3b), so exclusion X1 was dropped before the kickoff. Two methods were left for the candidate run,
each with its own fixture: the A3b fault point (the second pull failing before any layer frame) and
the A5 refusal of an alias in the selected image field.

| Run | Package | Verdict | Cells |
| --- | --- | --- | --- |
| Candidate | `8f684453` | Not accepted | Passed: A1 on H, D and E; A2 and A3 on H and D; A4 on H; A5 on H and D; A6, A7 and A8 on H; A7b on H with D; REG on H, D and E. A3b on H failed: Docker's "Already exists" frame for the image digest counted as a completed download on a failed pin pull (fixed in `f311f93c`). |
| Delta 1 | `f311f93c` | Accepted | A3b, A3, A1 and A2 on H; REG on H, D and E. |
| Exact main | `81a2f800` | Accepted | Tree equality with `41fdae66`; A6 on H in English and German with the new stop sentence and the remedy; REG on H, D and E (H on rerun, see limits). |

Matrix cells:
- A1: under a scoped registry delay the dialog lists the services with changing check states before
  the run starts (pending 18.9–19.85 s).
- A2: one candidate lookup fails; the refusal shows and only that service is marked failed.
- A3: each row with its own layer frames shows its own progress; a frame-free row shows the new
  image without counters. A3b: a pin pull that fails before its frames shows no completed download.
- A4: a literal hub `image:` ends with the layout code in run and overlay; container and `.env`
  unchanged; the card shows the hint instead of the button, also after a reload.
- A5: a stack with `x-` anchors updates with exactly one changed line; an alias image stays refused
  for that service with the anchor text.
- A6: the stack-root hint names the observed project and the remedy; following the remedy removes
  it.
- A7: a lost start reply keeps the control disabled until the plan settles; one POST.
- A7b: a failed registry lookup for an agent retries within the wait budget; the server-side gate
  was witnessed, so the conditional exclusion X2 was not applied.
- A8: an invalid stored minimum age loads with a warning; a young candidate is skipped with
  `update.minimum-age-young`.
- REG: the standard kit regression.

Automated bindings (CI on the merged head): the break-map tests B1–B7 with recorded red proofs,
including B2.5 for the failed pin pull with real Engine frames.

## Limits and follow-ups

- Exclusions: X2 was not applied. X3: no agent below contract 26 is usable in the sandbox, so the
  old-agent reason has no cell; the B7.1 test covers it in CI.
- The kit smoke assertion on the Security text length still expects the pre-M61 empty state. Every
  run used the corrected assertion from the kit run.
- REG on H failed once on exact main: a running update-check toast and the sticky header blocked the
  click on the install button for 15 s. The rerun passed 6 of 6. The same click failed and passed on
  rerun in M56 and M58; the first result stays recorded, and the kit's click handling is tracked
  privately.
- CI: every pushed head ran the full chain; heads superseded by a newer push were cancelled, and the
  accepted heads `8f684453`, `f311f93c` and `41fdae66` were green without reruns.
- Review nonblockers with user effect are listed in #880: the preparation read probes agent
  compatibility on every poll (S1-R1), and a late refusal leaves a row on "Checking" (AF-2).
