# Stack root with Compose in a subfolder

Decision for #833 (M59). It partially reverses the #406 decision, which refused a `COMPOSE_FILE` base file
in a subdirectory.

## Decision

A stack is registered by its **root** directory. The root holds a Compose file or a `.env` whose
`COMPOSE_FILE` selects files inside the root, possibly in a subfolder:

```
example/                 stack root, registered in Docklet
  .env                   COMPOSE_FILE=repo/docker-compose.yml plus all values
  repo/                  checkout
    docker-compose.yml
```

Docklet behaves like `docker compose` run in the root (checked against Docker Compose v5.8):

| Aspect | Rule |
|---|---|
| Interpolation and `COMPOSE_*` | the root `.env`; a `.env` beside a subfolder base is ignored |
| `COMPOSE_FILE` entries | relative to the root; every entry stays inside the root |
| Project directory | the directory of the first selected file; relative paths resolve from there |
| Project name | unchanged loader precedence (a top-level `name:` wins over Docklet's stored default) |
| Container label `working_dir` | the base file's directory |

A selection outside the root, or an absolute entry, stays refused as `compose.selection-unsupported`.
There is no implicit discovery of a Compose file one level down: without `COMPOSE_FILE`, a folder that
only groups stacks (for example `games/<server>/compose.yaml`) stays a grouping folder.

Rejected alternatives:
- detect a Compose file one level down automatically: ambiguous with grouping folders;
- keep #406 and register the subfolder: the root `.env` is lost, so deploys fall back to defaults;
- link the Compose file into the root: operator burden and broken relative paths.

## One decision point

`projects.StackRootForComposeFile` returns the root for a Compose file: the nearest ancestor inside the
projects directory whose `.env` selects that file as its base entry, else the file's own directory.
Every load path takes its env directory from it; the project directory stays the base file's directory.
Loads without a projects directory (metadata parsing) receive the root through `WithStackRoot`. A loaded
model carries its root in `PWD` (`ModelStackRoot`), as `docker compose` run in the root does.
Imported stacks outside the projects directory keep the flat layout.

Consumers that follow the rule: the executable loader, metadata and cache dependency discovery, include
listing, editor validation, the Compose writer (it writes the selected base file, never a new root file)
and recorded inputs (container labels whose `working_dir` lies below the root).
Included files keep their own sibling `.env` semantics.

## Discovery and inventory

Discovery treats a root whose selection resolves as a stack and does not descend further, so the
subfolder is never registered separately. A registration of the covered subfolder that already exists
leaves the inventory through discovery cleanup once the root was registered in the same pass, subject to
the cleanup's mass-removal guard: only the record is removed; nothing is stopped and no file changes. Its
restore points are not transferred; they remain as orphaned points an administrator can list and delete,
and the root starts a fresh history.

Containers match by their Compose project label (a top-level `name:` gives the same name to Docklet and
to `docker compose`). The inventory's directory fallback stays an exact match on the stack root, so an
unrelated stack in a subfolder never joins the parent; a stack's details also accept the base file's
directory. Without `name:` and with a different stored name, containers started by the CLI are not
attributed. The stack detail shows the name observed at the selected subfolder when there is no
explicit Compose name, just one differing label and no other registered owner for that name.
Set `name:` in the Compose file or `COMPOSE_PROJECT_NAME` in the root `.env` to align the names.
Existing containers keep their name: the hint says to stop them with `docker compose -p <observed> down`
before the stack starts again, so the two sets of containers do not clash.

A stack is identified by its path. Two stacks in different folders, such as `media/app` and
`games/app`, may have the same folder name; until schema 10 the second one never appeared. Without a
top-level `name:` both also share the Compose project name, so only a stack that owns all
containers with that name can act on them ([shared names](stack-env-and-peers.md#peers-547)).

## Lifecycle and restore

Capture stays relative to the stack root, so `repo/docker-compose.yml` is captured and restored inside the
stack. One root-relative primary path is used by every reader and writer. The outside-binding pre-scan
resolves references from the project directory and checks containment against the root. The single-file
and include/extends refusals are unchanged.

## Compatibility

The optional `composeProjectHint` detail field carries the observed project name and Docklet's default.
Older agent responses omit it. Agents before #833 still refuse such a stack with
`update.image-binding-unsupported` (binding reason `nested-compose-file`); the hub keeps relaying that
refusal for image updates and restores, so a mixed fleet shows the older agent's answer until it is
updated.
