# M53 pre-release fixes acceptance — 2026-12-01

The accepted package is main `950691139e528f116023873fce5729f8f10f0077`. It is the squash of the
[M53 closing PR #750](https://github.com/florianfinn/docklet-next/pull/750) from head `357cd85c`
on top of main `415aab94` (contract 29). Its tree is identical to that tested head. The sandbox
kit built every package locally from the exact source.

This file records sandbox acceptance only. It is not a product release, a published image or a
production deployment.

## Integrated steps

M53 (closing #749) covers #743, #745, #747 items 1–4 and #741. There is no contract, agent
protocol or database change.

- **Stack Start after Stop (#743), web only.**
  - On the stack page, Start, Stop and Restart are locked while a run of the stack is observed
    active.
  - After each settled run, they stay locked until a stack read that started after the settlement
    has published.
  - The settlement fence lives outside the page header, so a route change keeps it.
  - Earlier reads, optimistic cache writes and cancelled reads cannot release it.
  - A run that stays observed active is re-confirmed every 30 s.
  - The hub is unchanged (decision K-6). A `down` on a stopped stack remains a harmless run.
- **Outside-project binding (#745).**
  - The pre-load scan counts an `env_file` only on a service the document defines.
  - Merge keys and precedence follow the Compose YAML decoder.
  - One work budget bounds the scan; an exhausted scan is refused as unparsable.
  - Unused `x-*` blocks no longer refuse an update. A service-level `../shared.env` is still
    refused and named.
- **Daemon Info retry (#747 item 1).** A failed `Info` at the start of an image-update operation
  is retried once after 250 ms. Provenance and platform resolution use the final result.
- **Untracked Compose observation (#747 item 4).** A hub-local host lists containers once per
  pass. Direct and Edge keep one request per reference (decision K-7, follow-up #752).
- **Advice polish (#747 items 2 and 3).**
  - The image-row rebuild advice is a plain badge with a default cursor.
  - The container page shows no advice guidance until the container details answer.
- **Link contrast (#741).** The `Button` link variant uses the palette-derived primary text
  token, which is at least 4.5:1 for every palette.

Roles:
- The Claude main thread planned the milestone, implemented every step and made all review and
  acceptance fixes.
- Codex reviewed every commit range.
- Codex ran the sandbox runs. A Claude waiter watched the final checks.

| Review | Outcome |
| --- | --- |
| Review of the whole range on `e5fb99ae` (step and closing review, AUTO-1) | Failed with seven blockers in the #743 lock and the #745 scan. `e8d56bf6` attempted fixes for R-1 to R-5 and R-7; the next verify confirmed R-7, R-3 only for its original failure, and found the others incomplete. R-6, inactive Compose profiles, already existed on main and became #751. |
| Fix-only verify on `e8d56bf6` | Failed with V-1 to V-6. Both error classes had now failed twice, so the main thread wrote root-cause tables and rules AUTO-4 and AUTO-5 (posted on #749) and rebuilt both fixes in `95f70c1e`. |
| Fix-only verify on `95f70c1e` | Failed with four blockers, W-1 to W-4. W-1 (a missing guard for the active-run lock) and W-2 (no new read after a cancelled read) were fixed in `357cd85c` with red proofs. The main thread then classified W-3 (fence after an identity reset) and W-4 (scan termination after budget exhaustion) as nonblockers and fixed them in the same commit without red proofs. |
| Final verify on `357cd85c` | Passed under a closed blocking criterion. Its nonblockers went to #754. |

The implementation and each fix round came with tests that fail on an assertion under targeted
mutations; the reviews inspected those runs. The final verify confirmed the red proofs for W-1, W-2
and the A5 badge fix. R-6 remains follow-up #751.

Decisions:
- Maintainer, at kickoff (in the #749 body): retry Info once per operation; list containers once
  per host; an accessible primary text token for links. The main thread sets the acceptance
  matrix.
- Maintainer, after the producer map (K-6 and K-7, on #749):
  - **#743, web only.** A hub no-op for `down` would change durable run admission and would not
    fix the observed failure. It became follow-up #753.
  - **#747 item 4, hub-local only.** Batching Direct and Edge needs a contract change. It became
    dependency-gap #752.
- Main thread, posted on #749:
  - AUTO-1: one review range serves as both the step and the closing review.
  - AUTO-2: reuse `--primary-text` for links.
  - AUTO-3: an optional prop through the shared update panel.
  - AUTO-4: the settlement fence rule.
  - AUTO-5: the decoder-equal pre-scan.

## Results

Hosts are the sandbox's hub-local host H, Direct agent D and Edge agent E. The hub UI was driven
in Chromium.

| Run | Package | Verdict | Cells |
| --- | --- | --- | --- |
| Candidate | `e5fb99ae` | not accepted | Passed: A1 (10 Stop → Start cycles each on D and E, exactly one `down` and one `up` per cycle), A2, A3, A4, A6, A7, REG. Failed: A5, where the plain badge inherited `cursor: pointer` from its clickable image row (fixed in `bbe400d6`). |
| Delta 1 | `357cd85c` | accepted | Rerun after the review fixes: A1 (10 cycles each on D and E), A2 and A3 on H and D, A5 (computed cursor `default`) and REG. A4, A6 and A7 carried from the candidate; their sources were unchanged. |
| Exact-main | `95069113` | accepted | Tree identical to `357cd85c`. Build, smoke 21/21 and REG on H, D and E; A1 (10 cycles each on D and E) and A5. Other cells carried. |

Cell details:
- **A2:** the update was admitted with an unused `x-defaults` env_file.
- **A3:** the update dialog refused as outside-project and named `../shared.env`.
- **A4:** under an injected `/info` failure, the previous main package finished partial; the
  candidate succeeded and retried 251 ms later.
- **A6:** a MutationObserver saw no generic sentence while the details response was held.
- **A7:** 59 rendered link-button measurements across light and dark theme, default and a
  personal palette; the minimum was 4.52:1.

No cell was excluded. Under the matrix rule, #747 item 4 has no sandbox cell: its call count is
not observable without daemon instrumentation. It is covered by a Go test.

## Method and limits

- **A4 fault injection:** a labelled proxy on the sandbox network sat between the hub and its
  Docker socket. It failed exactly one versioned `GET /info` per arming and passed all other
  traffic. The hub's normal Docker endpoint was restored afterwards.
- **A1:** the browser gestures followed the standard regression's page-action locators. The run
  counted every browser `POST` to the project's `down` and `up` routes.
- **Evidence:** sandbox screenshots stay private.
- **Residue of the settlement fence (#754):** the stack overview menu does not use it. A run this
  client never observes as active still reaches the run gate's confirmation path, as on main.

Follow-ups:
- #751: inactive Compose profiles in the outside-project pre-scan.
- #752: a batch `check-local` request for Direct and Edge.
- #753: a hub no-op or typed refusal for `down` on a stopped stack.
- #754: the review nonblockers and the residue of the settlement fence.
