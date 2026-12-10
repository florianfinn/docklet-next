# M57 update correctness and failure clarity acceptance — 2026-12-10

The accepted package is main `87579af09c035bf3477cef087c5406ef29df2bdd`. It is the squash of the
[M57 closing PR #823](https://github.com/florianfinn/docklet-next/pull/823) from head `a6da41a1`;
the trees are identical. The sandbox kit built every package locally from the exact source.

This file records sandbox acceptance only. It is not a product release, a published image or a
production deployment.

## Integrated steps

M57 (closing #822) covers #803, #772 and #820, plus #724 items 4, 6 and 7, #709 items 1–3 and the
#630 presentation items. Agent contract stays 31; no database migration.

- **Install fence (#803, S1).** A stack update check takes the project's install fence before
  its first Docker read. Every verified image lifecycle (update, rebuild, restore) stamps the
  store-native key each selected service runs. A check observed before a newer stamp that did not
  see the stamped image keeps the stored row, and the check answers with the stored rows. Design:
  [install fence](../design/update-check-install-fence.md).
- **Failed image observations (#724 item 4, S1).** A failed image-level check invalidates only own
  results not newer than it, on all four writes of the failure chain.
- **Run records and coded frames (#772, #724 items 6 and 7, S2).** Failed runtime frames carry their
  code; the runtime defer no longer overwrites the lifecycle producer's record.
- **Deploy progress (#709 items 1 and 2, S2; item 3, S4a).** Stable build column with pull policy
  `never`, a root `builds` flag, one tinted width for raw output rows.
- **Drift backend (#820 D1, D5, D7, R8, S3).** Project attribution for drift, neutral drift read
  errors, isolated access test, Direct and Edge rebuild success test.
- **Web (S4a, S4b).** Translated failure reasons without JSON in run dialog, output and export;
  running update target rows spin; the stack link opens the stack page top; Settings › Updates
  reads once per settlement; drift confirmations queue one after the other; Rebuild and deploy
  uses the Redeploy path; the rebuild advice matches by Compose name and host.
- **Acceptance fixes.** Bulk start and bulk redeploy confirm drifted stacks one by one; each
  confirmed stack starts at once with its consent and one bulk result lists started and skipped
  stacks; results stay with the identity that started the action.

Roles:
- The Claude main thread planned the milestone, wrote the design note, implemented S1 and every
  fix, and integrated the worker steps.
- Codex workers implemented S2, S3, S4a and S4b.
- Each step was reviewed by the other provider. Codex ran the design review, the S1 reviews, the
  acceptance-fix reviews and all sandbox runs; Claude reviewed S2, S3 and the closing range.

| Review | Outcome |
| --- | --- |
| Design review (Codex) | Failed with six blockers (per-service stamps, whole K-6 chain, break-map rows, D10 disposition, ownership, matrix); folded in before the kickoff questions. |
| S1 install fence (Codex) | Failed: policy cleanup outside the K-6 guard, missing integration coverage, an invalid red proof. Fixed; verify failed again on connected-flow evidence, and the maintainer moved that test to #824 (K-7). |
| S2 and S3 (Claude) | Passed. |
| Closing review (Claude) on `9b5f7b54` | Passed; nonblockers in #825. |
| Acceptance fix B1 (Codex) | Failed: bulk start, bulk result ownership. Fixed; verify failed on the confirmation marker across an identity change; fixed; verify passed. |
| Acceptance fix B1 ordering (Codex) | Failed: results published under a new identity. Fixed; verify passed. |

Decisions:
- Maintainer: scope (2026-12-09); K-6 a failed image check invalidates only older own results;
  Q-2 the stack link opens the stack page top; D10 deferred, FIFO bulk confirmations, Rebuild
  through the Redeploy path, qualified restore-point wording; matrix and U1 rule; K-7 connected
  install-fence test as follow-up #824.
- Main thread (posted on #822): AUTO-1 Direct/Edge parity evidence for the fence; AUTO-2 the
  lifecycle preflight is covered by the equal-generation rule.

## Results

Hosts are the sandbox's hub-local host H, Direct agent D and Edge agent E. The hub UI was driven
in Chromium. The kit's registry delay was scoped to the update check's candidate lookup after its
Docker reads.

| Run | Package | Verdict | Cells |
| --- | --- | --- | --- |
| Baseline | main `8ae3c7eb` | Feasibility | F1, P2 and A1 reproduced; U1, C1 and B1 methods not yet established. |
| Early smoke | `3444f02a` | No verdict | Smoke and REG H/D/E passed; U1 method established; U1 H/D/E no stale badge. |
| Candidate | `9b5f7b54` | Not accepted | U1 H/D/E (under the rule), F1 EN/DE, P1, P2, A1, R1 H/D/E and REG passed; B1 failed (bulk redeploy sent both requests without consent, no confirmation). |
| Delta 2 | `c0819495` | Not accepted | REG H/D/E passed; B1 failed (the confirmed stack started only after the second decision). |
| Delta 3 | `23d4dbc8` | Accepted | B1 and REG H/D/E passed. |
| Exact main | `87579af0` | Accepted | REG H/D/E and B1 passed; served bundle matched the build; fixtures removed. |

Matrix cells:
- U1 a held stack check overlapping a stack update: no update offered afterwards, fresh check
  current (H, D, E). U1-red on main showed no stale badge either, so the agreed rule bound U1 to
  the automated break-map tests plus this practical observation.
- F1 a coded failure shows the translated reason in dialog, output, header, toast and export, in
  English and German.
- P1 stable build column with pull policy `never`; P2 tinted rows span the scroll width.
- B1 bulk redeploy of two drifted stacks: two confirmations in turn, the first starts at once with
  consent, the cancelled one sends nothing; the bulk result shows started and skipped.
- A1 the rebuild advice button with a path mapping targets the managed stack.
- R1 Rebuild and deploy from the stack header shows inline progress and succeeds on H, D and E.
- REG standard kit regression.

Automated bindings (CI on the merged head): #709 item 2, K-6, #630 items 1 and 3, #820 D1, D5,
D7 and R8, refusal queue identity reset, legacy uncoded frames, install-fence break map.

## Limits and follow-ups

- The connected check→install→late save→fresh check test and the other-writer interleavings are
  in #824; U1 is the practical evidence meanwhile.
- Commits after `23d4dbc8` change only identity-change edges of the bulk drift flow; automated
  tests cover them, and exact main reran B1.
- #825: deferred #820 items (D10, D2, D6, R2 backend) and nonblocking review and acceptance notes.
