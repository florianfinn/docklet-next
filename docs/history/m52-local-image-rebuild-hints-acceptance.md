# M52 local image rebuild hints acceptance — 2026-12-01

The accepted package is main `8d37216675a8ebba1814f71f944b4921d13fbe69`. It is the squash of the
[M52 closing PR #746](https://github.com/florianfinn/docklet-next/pull/746) from head `3ed6301f`
on top of main `2c982038` (contract 28), and its tree is identical to that tested head. The sandbox
kit built every package locally from the exact source.

This file records sandbox acceptance only. It is not a product release, a published image or a
production deployment.

## Integrated steps

M52 (closing #739) covers #736, #604 item M38-D7 and #724 items 1–3. Hub, agents and web share
agent contract 29. There is no database migration.

- **Rebuild advice (#736).**
  - Images without registry provenance get a typed `rebuildAdvice` when their latest completed
    scan has unignored findings with a fixed version that are High or Critical, or known-exploited
    while threat intelligence is enabled.
  - Image, container and project-service update results carry it, on Direct and Edge alike, only
    for callers with the vulnerability read right.
  - It never offers an update, pull or patch and never counts as an update.
  - Project advice needs a checked-local observation of the running image ID.
- **Rebuild guidance in container details**, built only from Docklet-owned stack data:
  - Managed Compose builds get two host commands (`build --pull --no-cache` and
    `up -d --no-deps`, with `--project-directory` and `-p`) when the inventory is current and the
    stack's recorded build reference and directory are usable; otherwise the neutral text applies.
  - Prebuilt `image:` services get a prebuilt text.
  - Other Compose projects get neutral external text.
- **Local observation coverage.**
  - Managed build-only services are checked under Docklet's deterministic build tag.
  - Host checks observe the images of untracked (CLI) Compose containers for local provenance
    only. This makes no registry request, adds no run target and creates no policy.
  - A container whose tag moved keeps its observation under its own image ID.
- **Registry provenance (#604 M38-D7).** On containerd image stores with Engine API 1.53 or later,
  images without `Identity.Pull` are classified `local` without a registry read. Classic stores
  and older APIs keep the previous rule.
- **Runtime-only stacks (#724 item 1).** Under Stacks → Updates, untracked Compose projects with
  updates appear as read-only rows that link their services to containers and count updates as
  the hub does.
- **Manual checks (#724 items 2 and 3).**
  - A proven platform mismatch answers 200 `unknown`.
  - Unique abbreviated container IDs resolve; unmatched and ambiguous prefixes answer 404.

Roles:
- The Claude main thread planned the milestone, implemented steps S1 and S4, and made the
  review and acceptance fixes.
- Codex workers implemented S2, S3 and the acceptance producers.
- Claude reviewed the Codex-written steps; Codex reviewed the Claude-written steps and the
  closing PR.
- The sandbox runs and the read-only diagnosis were delegated to Codex.

| Review | Outcome |
| --- | --- |
| Design review | Findings folded into the design note and the matrix before implementation. |
| S1 contract and decorator | Passed after four verify rounds. |
| S2, S3, S4 step reviews | S2 and S3 passed. S4 found seven blockers, all fixed with red proofs in `b9a4529b`. |
| Interim review of the acceptance producers `d742c20b` | Passed. Nonblocker AF-2 fixed in `52a653be`. |
| Closing review on `52a653be` | Failed with three blockers: project advice from configuration alone, a runtime-only chip losing a project-level update, and a 503 when the container list failed. Fixed in `d56a8ca4`. |
| Fix-only verifies on `d56a8ca4` and `a0c1a111` | The first left V-1 open: shared images inflated the runtime-only count. Fixed in `a0c1a111`; the second passed. A fixture nit was fixed in `3ed6301f`. |

Each behavioural blocker fix carries a test that fails on an assertion under a targeted mutation.

Decisions:

- Maintainer, at kickoff (K-1 to K-5, on #739):
  - Advice threshold: fixable findings only, High or Critical or known-exploited.
  - UI only, with a typed hub wire field and a contract bump on 28.
  - #724 items 2 and 3 in scope.
  - The main thread sets the acceptance matrix.
- Maintainer, after candidate run 1 (AUTO-17): observe untracked Compose images for local
  provenance only, without registry requests.
- Main thread, posted on #739 (AUTO-1 to AUTO-16), among them:
  - Compose guidance is built from Docklet-owned data only, and its path read never writes.
  - Platforms are compared canonically.
  - An assigned list fails closed while an agent is unavailable.

## Results

Hosts are the sandbox's hub-local host H, Direct agent D and Edge agent E. All three use the
containerd image store. Real Trivy scans of labelled fixture images were viewed through the hub
UI in Chromium.

| Run | Package | Verdict | Cells |
| --- | --- | --- | --- |
| Candidate 1 | `d3d7d2b8` | not accepted, 4/10 | Passed: L1, L2, U1, M2. Failed: R1–R4 (no producer observed build-only services or untracked Compose images, and the build tag mismatched), R5 (runner wait fault) and M1 (an agent per-container refusal hid the proven mismatch). |
| Candidate 2 | `52a653be` | not accepted | Passed: R1–R5, M1, U1, L2; M2 carried from candidate 1. Failed: L1, where a retained arm64 fixture from M1 failed the host check because the preflight archive was missing. |
| Candidate 3 | `52a653be` | accepted | L1 after the matrix preflight archive: 79/79 checked, 0 failed. R1–R5, M1, U1 and L2 carried from candidate 2, M2 from candidate 1. |
| Exact-main | `8d372166` | accepted | Delta for the closing fixes: R1 (all surfaces, details source `build`), R5 (source `image`), U1 (chip count equals the API count), L1 (80/80 checked). R2, R3, R4, M1, M2 and L2 carried from the candidate runs. |

No cell was excluded.

## Method and limits

- Candidate runs used `run.sh <head>` on H, D and E. REG compared the registry-backed fixtures
  with a baseline captured on the contract-28 parent package. Sandbox screenshots stay private
  evidence.
- Before an all-hosts check, the matrix preflight reversibly archives the labelled fixtures,
  matched by their current identity, whose update rows are in error. Non-default-platform containers still fail scheduled and host checks, which is
  unchanged behaviour. Only the manual check answers `unknown`.
- The ambiguous-prefix case of the abbreviated container ID is covered by a handler test only.
- Agents at contract 28 or lower omit rebuild advice, and their hosts show plain "Local" until
  upgraded. The local-only image check is never sent to them.

Follow-ups:
- #747: shared daemon Info failure in a hub-local host check, a pointer cursor on the image-row
  advice chip, a brief generic advice sentence while container details load, and a sequential
  untracked Compose observation.
