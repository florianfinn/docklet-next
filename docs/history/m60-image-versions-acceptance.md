# M60 image versions and variable-bound updates acceptance — 2026-12-12

The accepted package is main `6c88ce627a2c6a7d5fd32703f5c2b0eea87ea357`. It is the squash of the
[M60 closing PR #847](https://github.com/florianfinn/docklet-next/pull/847) from head `3396b295`;
the trees are identical. The sandbox kit built every package locally from the exact source.

This file records sandbox acceptance only. It is not a product release, a published image or a
production deployment.

## Integrated steps

M60 (closing #846) covers #841, #840, #844 and #834. Agent contract 32; v31 agents stay compatible.
No database migration. Design: [image versions and variable-bound updates](../design/image-versions-and-variable-updates.md).

- **Drift guard (S1, #834).** Every interpolated `image:` is drift-guarded. The baseline exemption
  applies only when all values came from the owned `.env` Docklet loaded.
- **Variable classification (S2, #840).** `image:` values using interpolation are classified as
  `whole`, `tag` or refused shapes, with the loaded input that supplied the value. The binding
  contract gains `shape`, `targetValue` and `sharedWith`.
- **Version defaults and automatic boundary (S3, #841).** Unlabelled complete stable SemVer tags
  offer patch and minor versions, keeping the `v` prefix. Majors, prereleases and 0.x minor steps
  need an explicit rule. Automatic runs install version steps only with an explicit update label.
- **Manual hint and opt-in draft (S4, #840).** Refused variable-bound updates show availability
  and a manual hint. An action opens the Compose editor with the opt-in label as an unsaved draft.
- **Opt-in rewrite (S5, #844).** With `docklet.update.env-write: "true"` Docklet rewrites only the
  effective assignment in the stack's own `.env`. Before writing, it proves through the executor's
  loader that only the selected images change.
- **Acceptance and review fixes.** A mixed automatic run reports the pending version step and the
  label rule. The service update detail offers the opt-in action. Unlabelled standalone containers
  with a version step are not admitted to automatic runs.

Roles:
- The Claude main thread planned the milestone, wrote the design note, integrated every step and
  wrote the S4, S5, acceptance and closing-review fixes.
- Codex workers implemented S1, S2, S3 (with two fix rounds), S4 and S5. Codex ran every sandbox run
  and the closing fix verify.
- Claude ran the step reviews, the verifies of Codex work and the closing review.

| Review | Outcome |
| --- | --- |
| Design review | Findings folded into the design note before the kickoff questions (DR1–DR10). |
| S1 | Passed; nonblocking findings fixed. |
| S2 | Failed: the web decoder rejected the new binding fields, and a resolved digest pin was not kept. Fixed with red proofs; passed after two verifies. |
| S3 | Merge regressions fixed first. Failed: scheduled narrowing skipped the shared-image check. A class sweep now re-runs every full-list guard after narrowing; verify passed. |
| S4 | Failed: rebuild text for variable reasons, and the opt-in offered without a proven shape. Fixed by the main thread with red proofs (yellow, no verify). |
| S5 | Failed: the environment was not compared, a failing inactive-profile load broke capture, and file-source secrets/configs could mount a rewritten file. Fixed with red proofs; passed after two verifies. |
| Closing review on `6b7086d4` | Failed with one blocker: unlabelled standalone containers were admitted and refused on the executor, leaving a failed activity and notification each window. Fixed in `3396b295`; verify passed. |

Decisions:
- Maintainer (2026-12-11/12): K-1 automatic version steps only with an explicit label; K-2 0.x
  minor treated like a major; K-3 opt-in label in the Compose file with a switch in Docklet or the
  editor; K-4 shared variables rewritten together; K-5 default-only variables get an appended line;
  K-6 approvals (branch, PR, merge, sandbox, follow-ups, read-only live diagnosis, release 1.18.0; no
  deployment); the CI history scan checks only new commits (#848).
- Main thread: K-7 `.env` written in place by the existing lifecycle writer; AUTO-1/AUTO-2 S2 and
  S3 fixes by Codex workers; AUTO-3 the opt-in switch opens an unsaved editor draft because no
  revision-checked Compose save exists.

## Results

Hosts are the sandbox's hub-local host H, Direct agent D and Edge agent E. The hub UI was driven in
Chromium.

| Run | Package | Verdict | Cells |
| --- | --- | --- | --- |
| Baseline | previous main | Reference | #834 reproduced: a redeploy with an unset variable recreated containers with the fallback image on H, D and E. |
| Candidate | `cc4c6509` | Not accepted | 27 of 30 passed. V3 on H and D failed: the mixed automatic outcome lacked the label explanation. SW on H failed: the opt-in action was missing in the service update detail. |
| Delta 1 | `6b7086d4` | Accepted | V3 on H and D, SW, H1, H2 and REG on H passed. |
| Exact main | `6c88ce62` | Accepted | U1 upgrade from v1.17.0, C1 on H and D, V1 on H, E1 on H, D and E with restore witnesses, V3 on H and REG on H, D and E passed; served bundles matched the builds. |

Matrix cells:
- DG1 a redeploy with an unset image variable is refused with `compose.image-drift`, containers unchanged.
- DG1-RC root-created containers stay refused. DG2 a changed `.env` value redeploys without drift and
  ignores a sibling `repo/.env`.
- V1 an unlabelled stable tag offers the next minor, never a major or prerelease. V2 a literal update
  rewrites the Compose file with a restore point. V3 a scheduled policy rebuilds, keeps the implicit
  version and names the label rule. V4 a `v` prefix is kept.
- H1 and H2 a refused variable-bound service shows the manual hint with the right value.
- E1 an opted-in update changes only the assignment line in `.env` and the restore point brings it
  back (E2). E3 shared variables update together or are refused. E4 a linked `.env` and E5 a missing
  opt-in are refused. K5 a default-only variable gets an appended line.
- SW the opt-in action opens an unsaved editor draft; saving makes the service eligible.
- C1 an unlabelled standalone container's version step is skipped before admission with no failed
  activity or notification; with a label it updates.
- U1 after upgrading from v1.17.0 workloads, contracts and checks are intact. REG standard kit regression.

Automated bindings (CI on the merged head): image variable classification, binding contract and web
decoder tests, tag policy selection, policy execution including the mixed and container cases,
lifecycle `.env` proof, writer and restore tests, Direct/Edge transport tests and the web hint and
opt-in tests.

## Limits and follow-ups

- The opt-in switch opens an editor draft; a background switch waits for a revision-checked Compose
  save (#849).
- A pending version step that the executor drops for another reason in a check race can still name
  the label rule; a restore guard on non-opted stacks with a linked projects path is unproven (#849).
- The CI history publication scan reached its 15-minute timeout twice on this milestone; #848 scans
  only new commits.
- The kit's supplementary setup smoke timed out on the security predicates in every run, as on the
  previous main; it is outside the matrix.
