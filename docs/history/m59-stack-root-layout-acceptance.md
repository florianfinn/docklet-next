# M59 stack root with Compose in a subfolder acceptance — 2026-12-10

The accepted package is main `dbb3f055c7f0e23e0071ac653940a5d1a5ccde62`. It is the squash of the
[M59 closing PR #835](https://github.com/florianfinn/docklet-next/pull/835) from head `a6e11d85`;
the trees are identical. The sandbox kit built every package locally from the exact source.

This file records sandbox acceptance only. It is not a product release, a published image or a
production deployment.

## Integrated steps

M59 (closing #833) lets a stack root's `.env` select its Compose file in a subfolder
(`COMPOSE_FILE=repo/docker-compose.yml`). Docklet behaves like `docker compose` run in the root. It
partially reverses #406. Agent contract stays 31; no database migration. Design:
[stack root layout](../design/stack-root-layout.md).

- **Stack root rule (S1).** `projects.StackRootForComposeFile` is the single decision point for
  loading, metadata, cache, include listing, validation, the Compose writer and recorded inputs. The
  root `.env` drives interpolation and `COMPOSE_*`; relative paths resolve from the base file's
  directory; selections outside the root stay refused as `compose.selection-unsupported`.
- **Discovery, matching and workspace (S2).** Discovery registers the root and stops there. A
  registration of the covered subfolder leaves the inventory (record only). Containers match by
  Compose project name, and the inventory's directory fallback stays exact. The workspace protects
  the selected file and directories that contain it; the editor tree names it.
- **Lifecycle (S3).** Capture, update checks, service updates and restore points use one
  root-relative primary path. The outside-binding pre-scan resolves from the base directory and checks
  containment against the root.
- **Copy (S4) and acceptance fix.** Older agents' refusal asks to update the agent. A stack without
  runtime status whose selection is invalid shows the reason in a full sentence.

Roles:
- The Claude main thread planned the milestone, wrote the design note, implemented every step and
  every review and acceptance fix.
- Codex ran the design review, every step review and verify, the acceptance-fix review, the closing
  review and all sandbox runs.

| Review | Outcome |
| --- | --- |
| Design review | Failed with five blockers: lifecycle readers keyed by base name, the outside-binding pre-scan directory, workspace and editor consumers, the covered-registration transition, and guards for matching and transport parity. All were folded in before the kickoff questions. |
| S1 | Failed: descendant working directories entered a parent's recorded attribution, a projection exposed recorded values, and a subfolder include kept the parent's working directory. Fixed with red proofs; verify passed. |
| S2 | Failed: the inventory fallback accepted unrelated descendants, and ordinary files could not move into the base folder. Fixed with red proofs. |
| S3 | Passed; one nonblocker (direct update-check test). |
| Acceptance fix `f9e924c8` | Passed; its note revealed an undoubled ICU apostrophe from S4, fixed in `a6e11d85`. |
| Closing review on `f9e924c8` and `a6e11d85` | Passed. |

Decisions:
- Maintainer (2026-12-10): K-1 a covered subfolder registration leaves the inventory automatically
  (record only; its restore points are not transferred to the root and remain as orphaned points, as
  the 1.17.0 train review found); K-2 matrix with no exclusions; K-3 approvals; K-4
  release train 1.17.0 after acceptance, deployment only with separate approval.
- Main thread: D-1 project-name precedence unchanged; D-2 bind-path protection also covers the root of a
  nested Docklet installation; D-3 the redeploy without a drift dialog is #834; D-4 no wire field,
  contract bump or migration.

## Results

Hosts are the sandbox's hub-local host H, Direct agent D and Edge agent E. The hub UI was driven in
Chromium.

| Run | Package | Verdict | Cells |
| --- | --- | --- | --- |
| Candidate | `7ecd7ec2` | Not accepted | A1–A5, A7 and REG (H, D, E) passed; A8 failed (no reason shown for a selection outside the root; the previous main behaved the same), and with it A6's A8 part on D and E. |
| Delta 1 | `f9e924c8` | Accepted | A8 on H and A6's A8 part on D and E passed. |
| Exact main | `dbb3f055` | Accepted | U1 upgrade from v1.16.0, A1, A3 on H and REG on H, D and E passed; served bundles matched the builds. |

Matrix cells:
- A1 a root started with the CLI is one stack with both services running.
- A2 a redeploy keeps the CLI-created container IDs, publishes the root `.env` port and binds
  `repo/data`; a changed root port takes effect.
- A3 the update check shows no refusal; updating one service rewrites `repo/docker-compose.yml` and
  leaves the other container; restore returns file and image (H after a hub restart).
- A4 the editor names, shows and saves `repo/docker-compose.yml` with no new root file; the workspace
  refuses to delete or rename the file or `repo`, and allows moving an ordinary file into `repo`.
- A5 a covered subfolder registration leaves the inventory; containers and files stay unchanged.
- A6 A1–A4 and A8 on Direct and Edge.
- A7 grouping folders still yield one stack per child.
- A8 a selection outside the root shows the reason and refuses deployment.
- U1 after upgrading from v1.16.0 a covered subfolder record is removed; container IDs and files stay
  unchanged.
- REG standard kit regression.

Automated bindings (CI on the merged head): the stack root, recorded-input, projection, workspace,
discovery, listing and lifecycle tests, the Direct/Edge transport test and the older-agent relay
test.

## Limits and follow-ups

- Containers started by the CLI are attributed only by Compose project name. Without a top-level
  `name:` and with a different stored name they are not attributed (#836).
- A `COMPOSE_FILE` known only from a recorded env file does not make an ancestor the stack root
  (#836).
- CI on `a6e11d85` failed once on the flaky
  `TestStreamedDownloadSurvivesAnIdleBudgetProxy/keep-alive` (noted on #576); the rerun passed.
- #834 tracks the dashboard redeploy that skipped the image drift guard.
