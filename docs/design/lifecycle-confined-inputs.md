# Confined lifecycle inputs and env files beside the stack

A Compose file in a subfolder of the projects directory may read an env file
above its own folder, for example `projects/dashboard/repo/compose.yaml` with
`env_file: ../.env` (a repository checkout with its secrets kept outside the
checkout). Image updates, restore and recovery refused such stacks as
`outside-project`. This note lets lifecycle operations accept them safely and
closes, for lifecycle capture, the gap that Compose opens env and label files
by pathname before Docklet has checked them.

## Decision

1. **Docklet reads every env and label file of a capture itself, once.**
   Lifecycle capture loads Compose with `SkipResolveEnvironment` and
   `SkipResolveLabels`. Docklet then resolves `env_file` and `label_file`
   from bytes it read through a capture reader:
   - confined to the projects directory (acfs, symlinks inside the root only),
   - one read per path, cached for the capture, so services that share a file
     reuse the same bytes,
   - charged once to the 4 MiB capture budget, which also bounds the reads.
   The same cached bytes then feed both resolution and capture (the writable
   `Files` or the hash-only `Outside` list), so the model and its evidence come
   from one read. Compose never opens these files during capture.
2. **Resolution mirrors compose-go.** `WithServicesEnvironmentResolved` and
   `WithServicesLabelsResolved` (compose-go v2.16.1, `types/project.go`) are
   short. Docklet mirrors them with `dotenv.ParseWithFormat` over the cached
   bytes: the same precedence and lookup order, the same `required` handling,
   discard of env files. A parity test loads fixtures both ways and requires
   equal models, so a compose-go upgrade that changes behaviour fails the test.
3. **Only env files may sit beside the stack.** An `env_file` inside the
   projects directory but outside the stack directory is a hash-only input
   (`Snapshot.Outside`). Beside-stack `label_file`, `configs` and `secrets`
   keep refusing as `outside-project`: there is no use case yet, and configs
   and secrets also pass through host path translation. The capture reader
   records each path's kind, so a label file cannot ride on an admitted env
   path.
4. **No aliasing with writable files.** Before any effect, capture compares
   file identity (`os.SameFile` on the resolved paths inside the root) of
   every hash-only input with every writable file. An overlap (symlink inside
   the root, or a hard link) refuses as `outside-project`. Writes could
   otherwise change a hash-only input.
5. **Unchanged:** literal paths outside the projects directory refuse in the
   pre-scan; recorded (label) env inputs keep their own confined reader;
   configs/secrets and their host path translation behave as on main.
   Interpolated and multi-document beside-stack env paths are allowed, because
   the reader confines every path Compose names, so the R2-era literal-only
   rule is no longer needed.

The hash-only rules for `Outside` stay as recorded in
[stack-env-and-peers](stack-env-and-peers.md): never written, bound into
`SavedRevision` only when non-empty, re-hashed confined and bounded before
every effect, `update.config-drift` for a changed baseline, and
`update.target-changed` for restore and recovery. Recovery accepts a fresh
source whose `Outside` list equals that of the saved or the intended
snapshot.

## Scope and limits

- Deploy and redeploy still let Compose read env files by pathname, as before.
  A deploy is the operator's own action and has no hash-only evidence to
  protect. Confining it is a separate decision.
- The stack's own `.env` (Docklet's env loader) and the Compose YAML itself
  are read as on main.
- Older agents keep refusing beside-stack files; the refusal text says to move
  the file into the stack directory, which works for every version.

## Break map

| # | Kind | Case | Expected | Proof |
|---|---|---|---|---|
| 1 | external data | beside env file: regular, symlink inside root, symlink out of root, missing (required / not required), FIFO, directory, larger than budget, two services sharing a 3 MiB file, swap after the first read | accepted / accepted / refused / refused / skipped / refused / refused / refused / accepted once (one read) / later reads come from the cache | capture tests with a read counter on the capture reader and a zero-load assertion on Compose for refusals |
| 2 | parity | env precedence (project env > service environment > earlier files), interpolation inside env files, `format: raw`, `required: false`, label files, discard of env files, profiles | model identical to the compose-go loader | parity test over fixtures (`Hash(model)` equal) |
| 3 | external data | beside `label_file`, beside config, beside secret, label file at an admitted env path | `outside-project` | capture tests |
| 4 | identity | beside env file symlinked or hard-linked to a writable stack file | `outside-project` before effects | capture test |
| 5 | persisted state | old sealed snapshots without `Outside` | hash and revision unchanged | existing store compatibility tests |
| 6 | lifecycle | changed beside file at admission, write, restart, restore, recovery; recovery across differing beside lists | zero effects, `update.target-changed`; recovery succeeds when files unchanged | existing beside tests |
| 7 | Direct/Edge | Edge agent with this version / older agent | same capture / refusal with stack-directory advice | agent shares the backend; text test |

## Rejected alternatives

- **Pre-check, then let Compose read:** leaves a window between check and
  read, and a budget per path instead of per read (review R3-01, R4-01, R4-03).
- **Stage a confined copy of the stack and load from it:** changes
  `WorkingDir` and every model path, which deploy and the hash evidence
  depend on.
- **A "stack root" above the Compose folder:** changes discovery, editor,
  backup, delete and proxy resolution for one layout.
