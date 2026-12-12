# Image versions and variable-bound updates

Decision for M60 (#841, #840, #844, #834; closing issue #846). Contract 32, no migration.

## Decisions

- **Version detection (#841).** An image with no update labels is checked for newer versions only when
  its tag is a complete stable SemVer tag (`1.2.3`, `v1.2.3`, CalVer such as `2026.8.6`). Newer patch and
  minor releases are offered. A different major version, a prerelease, or a minor step below 1.0 needs an
  explicit constraint or tag pattern (K-2). Every other tag (`latest`, `16-alpine`, `0.72.0-alpine`) is
  checked for rebuilds of the same tag only. Every policy without a tag pattern keeps the tag prefix style: `v1.2.3` is never followed by `1.3.0`.
  The update labels (`com.getarcaneapp.arcane.updater.strategy`, `.constraint`, `.tag-pattern`) still take
  precedence. The release note mentions that update counts rise once.
- **Automatic policies (K-1).** Automatic and scheduled policies install a version step only for
  services that have an explicit strategy, constraint or tag-pattern label. Under the default they install
  rebuilds only. In a mixed stack the rebuilds apply and the version steps stay visible: the job target
  succeeds, keeps the update available and names the label rule (`update.auto-excluded`). An unlabelled
  standalone container with a version step is not admitted: its target is skipped with that code and
  the update stays available. The selection
  boundary on the executor enforces this again before any effect.
- **Variable-bound images (#840).** Docklet classifies an `image:` that uses Compose interpolation by
  its shape. In `whole` shape one substitution is the entire value. In `tag` shape it is a literal
  repository followed by `:${VAR}`. Any other shape is refused with `variable-shape`.
  Docklet also records which loaded input supplied the effective value, following the M59 stack root
  rules. A value from any input other than the stack's own interpolation `.env` (the root `.env` per M59, or the `.env` beside the Compose file; regular file, no link) is refused with `variable-external`. Such inputs include recorded env files, `COMPOSE_ENV_FILES` overlays, process or override variables and a linked `.env`. A digest-pinned resolved image stays `digest-pinned`.
  When an update is available but cannot be applied, the stack shows it together with a manual hint
  that names the variable, the new value and the file.
- **Opt-in rewrite (#844).** The Compose service label `docklet.update.env-write: "true"` lets Docklet
  apply the update by changing that one assignment in the stack's own interpolation `.env` (K-3). Docklet
  offers a switch that sets or removes the label through the normal save path. Services that share the
  variable are updated together when all of them are opted in, use the variable only in `image:` and
  need the same value (K-4). A variable that has only a default gets a new assignment in the owned
  `.env` (K-5).
- **Drift guard (#834).** Any interpolated `image:` is drift-guarded, including shapes that cannot be
  rewritten. A running reference that equals Docklet's latest baseline is exempt only when the image
  expression used only values supplied by the owned interpolation input Docklet loaded (the regular,
  unlinked `.env` directly in the stack directory). Unset,
  empty-with-fallback, default-selected, ignored sibling and recorded/external env-file values give
  no exemption. Multiple substitutions require a loaded owned source for every value.

## Contract

`Binding` (types/image) gains optional `shape` (`whole`, `tag`), `targetValue` and `sharedWith` (at most
8 services, sorted by service name; the first eight form a preview when more consumers exist).
A saturated `sharedWith` list is not proof of exactly eight consumers and carries no total count.
Non-image consumers are named by the refusal binding's `service` when the effective service
configuration changes. The binding reuses `Path` for the stack-relative interpolation file and adds the reasons
`variable-shape`, `variable-external` and `variable-shared`. Older agents omit the fields. The web renders
the hint only when the fields are present. The agent contract moves from 31 to 32, and v31 agents stay
compatible.

## Writing the `.env`

The rewrite extends the image lifecycle (`PrepareImageLifecycle` → desired snapshot → lifecycle write on
the executor). It adds no route, so Direct and Edge use the existing lifecycle transport.
- **Proof before effect.** Docklet renders the desired snapshot, with the proposed `.env` bytes, through
  the executor's own loader without side effects. In the full effective configuration only the selected
  services' `image` may change, and only to the candidate. Otherwise the request is refused. This also
  covers the `.env` used as a service `env_file`, AutoInject and inactive profiles. The effective
  environment is compared as well: apart from the rewritten keys nothing may change (derived values),
  and no secret or config may read a rewritten key or mount a rewritten file (by path or file
  identity), because Compose reads those at deploy time.
  When inactive-profile inputs cannot be loaded, only the rewrite is refused; other operations keep
  working.
- **Byte-exact edit.** Only the effective assignment line changes, or one line is appended (K-5).
  Comments, order, quoting and line endings stay as they were. The last assignment wins;
  its single/double/unquoted style, `export` prefix, inline comment and trailing newline remain.
  A quoted value spanning physical lines is refused. Appends use the existing line ending
  (LF for an empty file); an absent `.env` is created only beside the primary Compose file.
  A nested root without its selecting `.env` is refused. New unsafe unquoted values use double quotes.
  YAML-style `KEY: value` assignments are not edited in place; the proof then refuses a mismatch.
- **File safety.** The file must be a regular file inside the stack root, with no symbolic link in any
  path component of its host path (also above the projects directory; such hosts are refused with
  `variable-external`). Stacks with hash-only inputs beside or outside the stack are refused. The existing lifecycle writer writes it in place (K-7), so inode, mode and bind
  mounts are preserved.
- **Restore and recovery.** The `.env` is already a captured lifecycle input, so the restore point
  brings back the old file and image. A crash after the write is not replayed: startup settles the run as
  interrupted and keeps the point.

## Rejected alternatives

- **A Docklet setting as the opt-in carrier.** It would need a migration and a stable service identity;
  the label lives with the operator's configuration.
- **Atomic replacement of `.env`.** It would break bind-mounted files and change the shared lifecycle
  writer contract.
- **A tag pattern that keeps suffixes by default (`-alpine`).** Out of scope; it can be added later as
  an explicit pattern.

## Operator update labels

Put selection labels on the Compose service (not on the image):

```yaml
services:
  app:
    image: registry.example.com/app:1.2.3
    labels:
      com.getarcaneapp.arcane.updater.strategy: auto
      com.getarcaneapp.arcane.updater.constraint: ">=1.2.3 <2.0.0"
```

`strategy: digest` checks only rebuilds of the same tag. `auto` selects complete stable
versions and otherwise checks rebuilds; `tag` requires a version tag. A `constraint`
opts into its SemVer range; `tag-pattern` selects matching tags, optionally extracting a
named `version` capture, for example `(?P<version>\d+\.\d+\.\d+)-alpine`.
An explicit digest strategy takes priority over both rules. With no labels, complete
stable SemVer tags offer patch/minor updates, preserving `v` prefixes; 0.x minor,
major and prerelease changes require explicit rules. Floating and variant tags check
same-tag rebuilds. Tag discovery is coalesced per repository within each check.

A scheduled policy needs a nonempty explicit strategy, constraint or tag-pattern to
install versions. Without one it installs same-tag rebuilds only when the check finds
no newer allowed version. When a newer version exists, the check returns that tag
candidate without checking the current tag digest; automatic execution skips it
and does not fall back to a same-tag rebuild. Removing the label before admission removes that permission;
Compose revision checks and the executor recheck protect admitted work too. Mixed
stacks apply eligible rebuilds and leave implicit versions visible. The update dialog
shows the effective strategy and whether it came from a label or the default. Older
agents that omit that information show no strategy claim.

After upgrading, the first fresh check can increase the update count once. Stored
checks made under the old digest default are not evidence that a version is current;
a fresh check replaces them under the new selection policy.

## Selection boundary order

Preflight checks requested service scope and drift before baseline selection, so drift keeps its
existing precedence. After version selection and K-1 narrowing, both preflight and observed execution
use `filterLifecycleCandidates`: validate each selection against the requested scope, apply minimum-age
expected manifests, K-1 and failure suppression, then validate the remaining service scope, shared
rebuild coupling and drift scope. An empty selection names minimum age before K-1 or suppression.
The desired-file proof runs only after those guards.

A successful mixed automatic outcome names `update.auto-excluded` only for an unapplied version
candidate whose pre-admission eligibility reports `policySource: default`; absent or labelled provenance makes no
claim. Contract 32 has no executor skip-reason field, so this is a conservative hub inference, not a
per-service receipt: an unlabelled candidate that becomes current during execution can still match.
Eligibility read failures omit the claim. The `.env` descriptor path guard belongs to opt-in rewrites;
restore and recovery of other captured inputs retain the confined lifecycle writer.
