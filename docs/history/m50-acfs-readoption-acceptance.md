# M50 acfs re-adoption acceptance — 2026-11-30

The accepted package is main `16aa34d0057cb6de267efeb7c2ce47d81310d1cc`, the squash of the
[M50 closing PR #722](https://github.com/florianfinn/docklet-next/pull/722) from head
`ceaba2d0` on top of main `c7467730`. Its tree is identical to that tested head. The sandbox
kit built every package locally from the exact source.

This file records sandbox acceptance only. It is not a product release, a published image or
a production deployment. The rebuilt tools helper is not published, and `DefaultToolsImage`
still points to tools 0.2.0 (acfs v0.6.2); publication and pinning are #726.

## Integrated steps

M50 (#713, closing #714) re-adopts the Arcane filesystem module acfs at v0.10.4
(`5abe520b6ee943c939de1bcc09b560138c2973b6`, previously v0.6.2 `3da7cfd4`). Design:
[acfs re-adoption](../design/acfs-readoption.md).

- S1 imports the exact upstream tree with provenance headers.
  - The identity `go.getarcane.app/acfs` is kept, and the upstream Kit imports are rewritten
    to the adopted Kit. `acfs/atomic` stays at v0.6.2.
  - chmod failures are returned at the three sites where upstream ignores EPERM/ENOTSUP.
    The #651 in-place chmod rule is ported.
  - `inventory-core.mjs` records a re-adopted module from its provenance revision, as long
    as its licence files are byte-identical.
- S2 builds the tools helper with `golang.org/x/sys` v0.50.0 from a checksum-pinned
  download stage and an offline file proxy. It updates the licence evidence, the
  inventories and the corresponding-source image. The helper protocol stays 2.
- S5 runs after M49 merged. It moves 115 calls in 26 backend files to `acfs.Root` methods
  and removes the temporary compatibility layer.

No migration, OpenAPI or agent protocol change.

Roles:
- The Claude main thread planned the milestone, implemented S1 and S5, integrated every step
  and made every correction.
- A Claude worker built S2.
- Codex reviewed the design, S1, S2 and the closing PR.
- The sandbox runs were delegated to Codex.

| Step | Review outcome |
| --- | --- |
| Plan, matrix and break map | The design review raised five blockers. Four were folded into the design note. One was rejected with evidence: Go 1.27 accepts the upstream promoted-field literal keys. |
| S1 | The review raised three blockers, all missing tests or red proofs: workspace rollback through the service, error and FIFO coverage, and producer-generated helper records. Fixed in `c7fd57ba`. Verify 1 found the proxy helper stat consumer still unguarded, fixed in `7e033fb8`. Verify 2 passed. |
| S2 | Passed with no findings. |
| Closing PR #722 | The review raised one blocker: the acfs contract tests still called the removed package functions after the compatibility layer was deleted. Fixed in `ea2c7dc8`; the verify passed. |

Each break-map row and every reviewed fix has an assertion-failure red proof. The one
exception is the added helper fields: strict decoding is equivalent there, so the red proofs
for that row are mutations that make a consumer depend on the new fields.

Maintainer decisions:

- At kickoff:
  - Q-1: callers migrate to `Root` within M50, after M49 merges.
  - Q-2: `acfs/atomic` stays.
  - Q-3: the module identity stays.
  - Moving Kit and acfs to `kit.getarcane.app` together, and the atomic writers to Kit
    `fs/atomic`, is #721.
- After the candidate run, X3: the C6 HelperWriter success path is excluded. Named-volume
  proxy sources are read-only by design (Q-HELPER-META), and both helpers must refuse them
  with `unsupported-metadata`.
- After exact-main run 1, X4: C8 at exact-main uses the previous main package `c7467730` as
  its baseline. The release v1.11.0 does not start on the schema-10 sandbox database, so the
  upgrade from v1.11.0 belongs to the next release train.

## Results

Hosts: H hub-local, D Direct agent, E Edge agent.

Environment-limit exclusions were satisfied by CI on the PR:
- X1: the arm64 tools image verify job passed.
- X2: the non-owner group-write chmod tests in the acfs package passed in `full-test`.

| Run | Head | Verdict | Cells |
| --- | --- | --- | --- |
| Candidate | `edc8fdfc` | not accepted, then X3 | Passed: C1 (H, D, E), C2, C3, C4, C5a and C5b (D, E), C6 ProjectWriter, C7, C8 (from `d71afeba`), C9, REG. C6 HelperWriter was refused by design. |
| Delta 1 | `5968806d` | accepted | C1 (H, D, E), C3, C6 with the X3 refusal on both helpers, C8 (from `7dc570cc` after M49, including a lifecycle edit), C9, REG |
| Exact-main 1 | `16aa34d0` | not accepted, then X4 | C1 (H), C5a (E) and REG passed. C8 could not run because v1.11.0 cannot start on the schema-10 database. |
| Exact-main 2 | `16aa34d0` | accepted | C8 (from `c7467730`: files, modes, inodes, volumes and Edge TLS kept; an edit and a browse succeed), REG (H/D/E exits 0) |

The runners recorded advisory request-budget deviations in REG. Baseline and candidate runs
showed the same counts, and none failed a cell. Runner faults (pruned TLS and proxy
fixtures, a fixture owner path, inotify exhaustion of unused proxy variants) were repaired
before the affected product gestures and documented in the run reports.

## Method and limits

- Each candidate and delta run first deployed the named baseline package with the kit,
  seeded files and fixtures through it, then upgraded with `run.sh <head> --reg` on H, D and
  E.
- The candidate helper for C5b was built from the exact head and pushed only to the
  sandbox's loopback registry.
- The default-helper cells cleared all tools overrides and checked which helper image
  actually ran.
- Not covered: the upgrade from v1.11.0 (X4); helper behaviour on arm64 hardware (CI only,
  X1); a constrained non-root writer (unit test only, X2); and named-volume proxy writes
  (X3, design limit).

Follow-ups: #726 (publish and pin the tools helper) and #721 (Kit re-adoption).
