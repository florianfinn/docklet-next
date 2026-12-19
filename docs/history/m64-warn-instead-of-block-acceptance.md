# M64 warn instead of block acceptance — 2026-12-19

The accepted package is main `e7bf8dbfb5c3be2445ff7fd7881846492bf59dc4`. It is the squash of the
[M64 closing PR #896](https://github.com/florianfinn/docklet-next/pull/896) from head `b680c6c5`;
the trees are identical. The sandbox kit built every package locally from the exact source.

This file records sandbox acceptance only. It is not a product release, a published image or a
production deployment.

## Integrated steps

M64 (closing #885) covers #533 and #853. Agent contract 34 → 35, hub-first; the v34 fingerprint
stays accepted for agents and modules. No migration. Design:
[warn instead of block](../design/warn-instead-of-block.md).

- **Contract 35 (S0).** The version bump; each later step added its wire vocabulary to the
  unreleased v35 surface.
- **Drift check that could not run (S1, W1 and W2).** A failed image drift observation refuses with
  `compose.drift-unavailable` and a named reason (compose file, baseline or containers). Stack deploy,
  start, redeploy, rebuild, bulk deploy and the stack update dialog show the reason and proceed after
  confirmation. The confirmation echoes a digest of that exact unreadable fact, and the executing host
  re-reads it. Drift lists cut at four running references carry a full-set digest and are
  confirmable. The recorded `--env-file` attribution stays a hard block; container redeploy, updater
  batches and scheduled updates keep refusing.
- **Containers of an unresolved Compose project (S2, W3).** Start, stop and restart of such a container
  warn (external project, or possibly owned by named unreadable stacks) and run after confirmation,
  with a `runtime.parent-acknowledged` audit message. Recreate, update, restore, Auto Heal, duplicate
  owners and stack actions stay hard. A stack action refused because a file the stack needs is
  unreadable names that file with the runtime uid and gid.
- **Host removal with unsettled runs (S3, W4).** The removal dialog lists runs with an unknown outcome
  and releases them with one confirmation, in one transaction with the removal. A run that is proven
  running or still dispatching on a reachable host keeps blocking.
- **Agent restart with an unreadable backup state (S4, W5).** The restart offers "Restart anyway"; a
  proven running backup or restore stays `host.busy`.
- **Honest unreadable reasons (S5, E1 and E2).** Stack update and restore name an unreadable input
  file; self-update reports `update.self-file-unreadable`; an unreadable stack `.env` on editor save,
  workspace apply and down shows a typed problem with uid and gid. No host path appears in responses.
- **Direct env-write switch (S6, #853).** The switch in the service update detail saves only the
  label line through a server-side splice under the Compose content lock, guarded by the saved
  revision. A concurrent edit shows a conflict text. Hosts below contract 35 keep the editor draft.

Roles:
- The Claude main thread planned the milestone, wrote the design note, S0 and the S1 backend,
  integrated every step and wrote both acceptance fixes.
- Claude workers implemented S1 web, S2, S3 with S4, S5 and S6; three Codex worker attempts ended
  without code, so the workers moved to Claude (AUTO-2).
- Codex ran the design review, every step review and the closing review. Claude ran the candidate,
  delta and exact-main runs.

| Review | Outcome |
| --- | --- |
| Design review | Passed with two acceptance-cell blockers (the A1 and A4 triggers), folded into the note before go. |
| S1 backend (red) | Failed. Missing break-map tests BW1.2, BW1.5 and BW1.6; added with red proofs, verify 1 passed. |
| S1 web, S2, S3 with S4, S5, S6 | Passed without findings. |
| Acceptance fixes `efaff7fb`, `b680c6c5` | Passed. |
| Closing review on `b680c6c5` | Passed without findings; the step-reviewed ranges were unchanged. |

Decisions:
- **Maintainer, kickoff 2026-12-19:** W1–W5 confirmable, E1 and E2 honest reasons with the block
  kept, the keep-hard list, #853 in scope, approvals (branch, PR, merge, sandbox, record, follow-ups)
  and release 1.22.0 after acceptance on exact main; no deployment.
- **Main thread:** AUTO-1 to AUTO-8, posted on #885. Among them: no migration; W1 keeps HTTP 503;
  the W5 acknowledgement stays in memory; the parent warning rides in the resolve answer; the
  env-write route has no hub forwarding gate; the env-unreadable detail names any safe stack file.

## Results

Hosts are the sandbox's hub-local host H, Direct agent D and Edge agent E. The hub UI was driven in
Chromium. No baseline run was needed: every cell is behavioural, and each fault injection was
witnessed on the server side (database row, file mode, process user) before the gesture.

| Run | Package | Verdict | Cells |
| --- | --- | --- | --- |
| Candidate | `f35f5778` | Not accepted | Passed: A2 on H and D; A3 on H, D and E; A4 on H; A5 on D and E; A6 on D; A7 on D and E; A8 `.env` parts on H and D; A9 on H, D and E; A10 on H; REG on H, D and E. Failed: A1 on H, D and E (the stack page lost the drift-unavailable detail, fixed in `efaff7fb`) and the A8 update part on H and D (an unreadable `env_file` showed a generic host text). |
| Delta 1 | `efaff7fb` | Not accepted | A1 passed on H, D and E; REG passed. The A8 update part still failed: the dialog ignored the server's file detail (fixed in `b680c6c5`). |
| Delta 2 | `b680c6c5` | Accepted | A8 update part on H and D; REG on H, D and E. |
| Exact main | `e7bf8dbf` | Accepted | Tree equality with `b680c6c5`; smoke and REG on H, D and E; A1 on H as a packaging witness. |

Matrix cells:
- A1: a corrupted baseline payload shows the baseline reason; confirm redeploys with the witnessed
  digest, cancel sends nothing.
- A2: more than four running references show four plus a marker; the full-set digest confirms.
- A3: an external Compose project's container warns on start, stop and restart and runs after
  confirm with the audit message; redeploy and update stay refused.
- A4: a second stack with an unreadable compose file is named as a possible owner.
- A5: removing a host with an outcome-unknown run releases the run (`environment-removal`) with one
  confirm.
- A6: a running run on a reachable host blocks removal without a confirm action.
- A7: an agent restart during a running backup is refused with `host.busy` and no override; the
  instance is unchanged.
- A8: an unreadable beside-stack `env_file` is named in the update dialog; an unreadable `.env` shows
  uid and gid on save and down; no absolute host path in any response.
- A9: the env-write switch adds and removes exactly the label line on map- and list-form stacks.
- A10: a concurrent editor save makes the switch show the conflict text and write nothing.
- REG: the standard kit regression.

Automated bindings (CI on the merged head): the break-map tests with recorded red proofs, including
the drift-unavailable consent per caller, the execution re-check and the contract-35 gates.

## Limits and follow-ups

- Exclusion X1: an unreadable backup state has no production trigger in the sandbox, so W5's
  "Restart anyway" path has no cell; the B5 tests cover it in CI. No other exclusion was used.
- The kit smoke assertion on the Security text length still expects the pre-M61 empty state. Every
  run used the corrected assertion.
- REG on H failed once in delta 1: the known update-check toast blocked the install click. The
  second rerun passed; the first result stays recorded.
- Repeated attempts in the candidate run (A3, A7, A8 on H, A10) were runner faults before or in the
  assertion, not product failures; the counted attempts are in the private run reports.
- While an `env_file` is unreadable, the update dialog's own baseline and eligibility reads show the
  generic restore-point text; only the refusal after the click names the file. Listed in #880.
- The container page does not refresh its state after a stop until a reload; this is general
  behaviour and older than M64.
