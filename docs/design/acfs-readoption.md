# acfs re-adoption (v0.10.4)

M50 (#713, closing #714) moves the adopted Arcane filesystem module
`third_party/arcane/acfs` from v0.6.2 (`3da7cfd43c4da62bc06fd384b7da5f109ce010fb`)
to v0.10.4 (`5abe520b6ee943c939de1bcc09b560138c2973b6`, getarcaneapp/kit
`acfs/v0.6.2...acfs/v0.10.4`). Operator-visible file behaviour stays the same
except the documented hardening below.

## Decision

1. **Exact import, mechanical identity rewrite.** Every upstream acfs file at the
   target revision is copied with a provenance header. Upstream moved to
   `kit.getarcane.app/acfs` and imports `kit.getarcane.app` plus
   `kit.getarcane.app/fs`. Docklet keeps the identity `go.getarcane.app/acfs`
   (arcane-adoption.md: adopted helpers keep their module identity) and rewrites
   those imports to the adopted Kit (`go.getarcane.app/kit/pkg`,
   `go.getarcane.app/kit/pkg/fs`). acfs uses only `Ternary`, `FromPtr`,
   `LogicalPath`, `NormalizeLogicalPath`, `FormatMode` and `ErrInvalidPath` from
   Kit; the adopted Kit's `pkg/fs/fs.go` matches upstream `kit/fs/fs.go` at the
   target apart from its import and keyed struct literals, so the Kit stays as it is.
   Rejected: adopting Kit v0.7.5 (another module upgrade, out of scope);
   renaming the module (56 caller files plus `sys/crypto` change only an import path).
2. **Callers move to `Root`.** Upstream turned the package-level operations into
   `Root` methods and added options (`c6fa5b7`, `ac646a7`, `153e344`). Every
   caller in `backend/` and `sys/crypto` calls `acfs.Root{Path: root}.Method`
   with the options that keep its current behaviour: zero (unlimited)
   `ListOptions`/`WalkOptions`, `StatOptions{FollowFinal}` as before,
   `WriteFromOptions{Size, Mode}`, `Root.Apply(ctx, staging Root, …)`,
   `CopyTo`/`MirrorTo`. The migration
   landed after M49 had merged, because M49 changed the same files in
   `internal/project`, `pkg/projects` and `internal/proxy`; a temporary
   compatibility layer bridged the interval and is gone. The lifecycle write seam
   keeps its function signature as a thin wrapper over `Root.Write`.
   Rejected: a permanent compatibility
   layer (a lasting deviation every re-adoption carries).
3. **Keep `acfs/atomic`.** Upstream removed `acfs/atomic` (moved to Kit
   `fs/atomic`, `7fa8a31`). The adopted `atomic/` package stays at its v0.6.2
   revision with its own header. Kit `fs/atomic` ignores `EPERM`/`ENOTSUP` from
   chmod; for Edge CA keys and secrets a silently skipped chmod is not acceptable.
   The eight importers (`sys/crypto`, CLI, Edge TLS, project backup/writer) stay
   unchanged.
4. **chmod failures stay errors (#651 ported, `0635971` reverted).** Upstream
   in-place `Write` chmods whenever the full mode differs and, since `0635971`,
   ignores `EPERM` and `ENOTSUP` there, on the temporary file of atomic
   `Write`/`WriteFrom`, and on files created by `Apply`. Docklet keeps the v0.6.2
   contract: every chmod failure is returned and nothing is published after it.
   In-place writes keep the #651 rule: chmod only when the permission bits differ
   or a requested set-ID/sticky bit is missing. The same predicate decides the
   identical-content skip (identical bytes and satisfied mode → no write, no chmod).
5. **Hardening accepted as is.** Descriptor-relative mutations and copy-source walk
   (`ed0b005`, `c54f48c`; `openat2` with an `openat` fallback), file-type checks
   before opening read/copy targets (`085bd83`: FIFOs and devices are refused instead
   of blocking), rename onto a directory reports `ErrAlreadyExists` (`6b0fec5`),
   chunked and streamed comparisons (`d385e46`, `6154107`), bounded enumeration
   (`9ce8364`, `a09cd91`) and streamed CLI `list` output (`dce87b1`). The
   setuid/setgid strip (`8f0dd88`) is already on main (#718) and now arrives as
   the upstream file.
6. **Go 1.27 literal keys.** Upstream `read.go` initializes promoted fields of an
   embedded struct in a composite literal; Go 1.27 (`go1.27.4` locally,
   `golang:1.27.2` in the tools build) accepts this, so no deviation is needed.
7. **Size.** Upstream `acfs_test.go` (1,019 lines) is split by topic into files
   below 1,000 lines; no size-baseline exemption.
8. **Tools helper.** The helper gains `golang.org/x/sys` v0.50.0 (`openat2`,
   `renameat2`). The build stays offline: a networked download stage fetches the
   module's `.info`, `.mod` and `.zip` from the Go module proxy, verifies sha256 pins
   from `inputs.env`, and the `--network=none` build reads them through
   `GOPROXY=file://…` with `GOSUMDB=off`, so `go.sum` (`h1:` hashes equal to
   `backend/go.sum`) verifies the content again. The corresponding-source target
   ships the module zip; the runtime image carries the x/sys BSD-3-Clause notice,
   and the linked module/package inventory and licence evidence include it. Pins move to v0.10.4 /
   `5abe520b…`; protocol stays 2. Rejected: vendoring x/sys source into the repository
   (thousands of generated files for two syscalls); replacing `unix` calls with
   `syscall` (a deviation in the confinement core).
9. **No tools image publication in M50.** `DefaultToolsImage` keeps the published
   0.2.0 pin (acfs v0.6.2, protocol 2). Publication of the next tools tag and the
   separate pin PR follow tools-image.md after explicit approval. Until then a hub
   on this package drives the 0.2.0 helper; a locally built image is used only through
   the existing per-environment `toolsImage` override in acceptance.

## Contract

- Go API used by Docklet: `Root` methods (after the migration step); `Host` is
  available but unused.
- Helper protocol 2 unchanged. `stat`, `list` and `walk` entries gain `device`,
  `inode`, `uid`, `gid` (always present). Backend decoders are non-strict
  (`volume/children/workspace`, `proxy/hostio`); the workspace revision hash uses
  path, classification, size, mtime and mode only, so revisions do not change.
  `list` is used only by `deploy/tools/contract.mjs` (exit status asserted first).
- No OpenAPI, agent protocol, migration or contract-version change.
- Module graph: backend already selects `golang.org/x/sys v0.50.0`; acfs and
  `sys/crypto` gain it in `go.mod`/`go.sum`. Inventories (`inventory-arcane.mjs`),
  `core-import.json`, `tools-embedded.json` and `tools-image.json` are regenerated.

## State and lifecycle

No persisted Docklet state changes. Persisted files are operator data: project
directories, backups, volume contents, Edge TLS assets. The upgrade keeps their
bytes, modes and inodes; in-place writes after the upgrade follow decision 4.
Partial state: `Apply` reports the failed change index as before; in-place writes
can be partial on failure as before. Mixed versions: new hub with 0.2.0 helper
(default) and with the locally built helper both speak protocol 2.

## Break map

| # | Row kind | Case | Decision | Entry boundary | Test (real transport?) | Red mutation |
|---|---|---|---|---|---|---|
| 1 | persisted data | in-place edit of a file whose permission bits match and that carries unrequested special bits, writer not owner | no chmod, write succeeds, special bits kept | `write.go` in-place path | ported `write_chmod_test.go` (chmod seam fails if called) | use upstream full-mode comparison |
| 1b | persisted data | in-place edit requesting a missing setgid bit | chmod called | same | seam records the call | skip chmod when permission bits match |
| 2 | persisted data | chmod fails with `EPERM` or `ENOTSUP`: in-place write, atomic `Write`/`WriteFrom` temporary file, `Apply` create/update | error returned; atomic target unchanged, no temporary left, Apply reports the change index | `write.go`, `apply.go` chmod calls | regressions via chmod seams returning `fs.ErrPermission` and `errors.ErrUnsupported` | restore upstream tolerance at any one site |
| 3 | persisted data | identical content, existing special bits not requested | no write, no chmod, inode and mtime kept | identical-content skip | ported `TestInPlaceWriteKeepsExistingSpecialBitsWithoutChmod` + mtime assertion | skip only on exact mode equality |
| 4 | external data entry | each v0.6.2 package-level function used by callers, replaced by its `Root` call | v0.6.2 semantics via `Root`; known upstream differences listed in the compat test (`LogicalPath` rejects an empty root, `ErrReplaced` on a replaced staged file) | `compat.go`, then each migrated call site | table test per operation on a temp root (kept after compat.go is deleted): FollowFinal, unlimited ListEach/Walk and WalkBounded truncation, WriteFrom size mismatch, Apply staging, dangling-link `Exists`, missing-path `Remove`/`RemoveAll`, `MkdirAll` onto a file, read limit/seek/cancel, `WriteAt`, zero `WriteOptions`, lexical `LogicalPath`, reserved temporary names | swap FollowFinal; pass a list limit |
| 4b | partial state | Apply fails at change k | first k changes applied, `ApplyError{Index,Operation,Path}`; workspace caller rolls back its scoped backup | `apply.go` → `volume/children/workspace/mutations.go`, `project/children/workspace/service.go:150` | upstream index test + workspace apply failure test restoring bytes and modes | skip restore on error |
| 4c | persisted data | CopyDir/MirrorDir: unreadable/unwritable entries, same-size changed content, identical files, preserve list, pruning | v0.6.2 results; identical files keep inodes; same-size change rewritten | `copy.go` → `pkg/projects/fs_backup*.go` | existing copy tests ported + same-size change case | compare by size only |
| 5 | new code path | rename onto an existing directory | `ErrAlreadyExists`, mapped like `ErrNotEmpty` to the conflict code | `project/children/workspace/service.go:189` | workspace rename test onto a directory → conflict | map only `ErrNotEmpty` |
| 6 | external data entry | FIFO or device inside a directory the scoped backup copies, or a FIFO read through the workspace | copy records it as uncopyable without blocking; read refused with `ErrNotFile`, mapped to the existing error code | `pkg/projects/fs_backup.go:167`, workspace read | scoped backup test with a nested FIFO (timeout guard) + workspace read test | drop the type check |
| 6b | new error | `ErrReplaced`, `ErrNotFile`, `ErrIsDirectory` reaching callers | mapped to existing codes (conflict / invalid path) or returned as internal errors as today | `project/children/workspace/service.go:189-228` | mapping table test | — |
| 7 | external data entry | helper JSON with the new fields (new helper) and without them (0.2.0 helper) | both decode; revision unchanged | `volume/children/workspace/workspace_projection.go`, `proxy/hostio/helper.go` | decode test with a v0.6.2-shaped literal and a v0.10.4 producer encoding; acceptance C5 on real helpers | strict decode |
| 8 | external data entry | walk emits a complete, valid stream and then exits non-zero | error wins over parsed records | `volume/children/workspace/service.go:165` | test with complete stream + trailer + exit error → error | prefer parse result |
| 9 | confinement | symlink or `..` escape on write/rename/remove; kernel or seccomp without `openat2` | refused; `openat` fallback used | `dir_linux.go` | upstream suite incl. forced openat walk; Docklet workspace escape test | remove `RESOLVE_BENEATH` |
| 10 | transport parity | Direct vs Edge agent | same in-process acfs on each agent; helper via agent Docker | agents run the same core | acceptance cells on D and E | — |
| 11 | migration / upgrade | previous package with existing projects, modes (0640, setgid dir), backups, Edge TLS | unchanged files; edit/deploy/restore work; Edge reconnects | package upgrade | acceptance C8 (rerun on combined state after M49) | — |
| 12 | build input | x/sys module zip with a wrong hash | build fails before compiling | Dockerfile download stage | executable check: build the download stage with a mismatched pin and assert failure (local, evidence kept) + recipe test | accept unpinned download |

## Open product questions

Settled at kickoff (2026-11-29): callers migrate to `Root` within M50 after M49;
`acfs/atomic` stays; identity stays `go.getarcane.app/acfs`. A later Kit
re-adoption moves Kit and acfs to `kit.getarcane.app` together and the atomic
writers to Kit `fs/atomic` with a strict-chmod deviation. New helper hardening
reaches the default tools image only after a later approved tools publication
and pin.

## Acceptance cells this step needs

See the M50 matrix on #714: project create/edit/deploy (H, D, E), mode-preserving
edit (D), project backup/restore (H, E), upload (H), volume browse/edit/backup with
the default 0.2.0 helper (D, E) and the locally built helper (D), proxy host file
write, Edge TLS after hub restart (E), upgrade from the previous package, hardening
probes (symlink escape, FIFO), standard regression.
