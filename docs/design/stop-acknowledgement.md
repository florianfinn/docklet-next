# Stop acknowledgements

Stopping a failed stack or container acknowledges its failed members as
intentionally stopped: they turn grey and stay grey until their next start.
This note replaces the start-time comparison of the stop intents from
[runtime history](runtime-history.md) section 3 (#703).

## Decision

An acknowledgement belongs to one start generation of one container: the pair
of Docker container id and Docker `State.StartedAt`, read before the
operation. The sample reports a container as acknowledged only while its
current `StartedAt` equals an acknowledged generation. Any later start creates
a new generation, so the acknowledgement ends regardless of who started the
container or in which order operations finished.

Rejected:
- Time-ordered intents (`RecordedAt` against `StartedAt`, the current model and
  #702): stamping after the operation masks a start during it; stamping before
  it lets an older operation that finishes later overwrite a newer intent, and
  SQLite's microsecond precision breaks newest-wins within one microsecond.
- Hub-side acknowledgement: Direct and Edge hosts sample on their own host;
  only the owning host sees every start.

## Contract

- Table `runtime_stop_intents` gains `started_at TEXT NOT NULL`, the exact
  `StartedAt` string Docker returned; primary key `(container_id, started_at)`.
  Inserts are idempotent (`ON CONFLICT DO NOTHING`); no row is ever updated.
  `recorded_at` stays for cleanup of rows whose container is gone.
- Migration `010_stop_acknowledgement.sql` rebuilds the table and copies
  existing rows with `started_at = ''` (legacy rows).
- The sample DTO (`stopIntent`), the hub condition (`stopped`/`intent`), the
  OpenAPI document and the agent protocol do not change. Hub and agent share a
  version; an older agent keeps its own time-ordered behaviour for its host.

## Producers

All producers run on the owning host, as before.

- **Stack stop and down** (`service_stop.go`, `service_mutations.go`). Before
  the Compose call the producer selects members and inspects each one:
  - active members (`running`, `restarting`, `paused`) the way Compose stop
    selects them: project label equals the Compose name, a config-hash label is
    present, `oneoff=False`, service in the model's service list;
  - already stopped members (`exited`, `dead`, `created`) by the stack
    listing's membership rule (`listing.ProjectContainers`, including
    working-directory attribution), so a failed job, hook or orphan the stack
    shows is acknowledged too.
  After a successful Compose call it inserts one row per member with the
  generation read before the call. A failed call records nothing. A member
  removed by `down` loses its row at cleanup.
- **Container stop** (`container/service.go`, also used by Stop All). The
  existing inspect before `ContainerStop` gives the generation; after a
  successful stop one row is inserted. This includes an already exited
  container, as today.
- A member that vanished or failed to inspect before the call gets no row; the
  operation itself is unaffected.

## Consumer and cleanup (sample producer)

`StartedAt` is an opaque equality token; no rule compares generations or
timestamps by order (Docker does not guarantee a growing start time, for
example after a daemon clock step). The sample reads the acknowledgement rows
**before** its inventory (`ContainerList`) and keeps that set as the cleanup
candidates. After the inventory and inspects:

| Candidate row | Container in this sample | Effect |
|---|---|---|
| `(id, g)` | inspected, `StartedAt == g` | `StopIntent = true` |
| `(id, g)` | inspected, `StartedAt != g` | delete exactly `(id, g)`: the row existed before the inspect, so the container started again after `g` was acknowledged |
| `(id, g)` | uninspected (timeout) | keep |
| `(id, g)` | absent from the list, or inspect 404 | delete exactly `(id, g)`: the row existed before the list, ids are never reused |
| legacy `(id, '')` | inspected | if `StartedAt` ≤ `recorded_at` (the previous rule, applied once): insert `(id, StartedAt)` and mark acknowledged; delete the legacy row either way |
| legacy `(id, '')` | absent or 404 | delete |

Rows inserted after the candidate read are not candidates, so no
acknowledgement written during a sample can be deleted by it; they are cleaned
up, if needed, by the next sample. The acknowledged set is read again after the
inspects, so such a row can already mark its container in this sample.
Every delete names the full key. Docker reports a never-started container's
`StartedAt` as the formatted zero time, never as `''`, so the empty key only
marks legacy rows.

## Web

- A stack offers Stop (stack header and the stack list row menu) when a member
  is running (including `restarting`, as today; `paused` maps to unknown and
  already keeps Stop) or a listed member's condition is `down`.
- Known limit: the assigned-user stack detail reads members from
  `/projects/{id}/runtime` (Compose `ps`, which drops hooks without a
  config-hash label), and the hub's stack condition attributes containers by the
  Compose project label only, not by the listing's working-directory fallback.
  A stack whose only failed member is such a hook gets no Stop offer in the
  assigned-user detail, as today. The maintainer kept this limit (assigned users
  are rare); the web decoder keeps dropping stack condition rows.
- A container offers Stop next to Start when it is not running and its
  condition is `down`: container page and container menu.
- Start stays offered for a stopped or failed stack and container.
- After the Stop the member turns grey on the next condition refresh.
- Other Docker stops inside recreate, update, restore and self-update are
  lifecycle steps, not operator stops, and record nothing.

## Break map

| # | Row kind | Case | Decision | Entry boundary | Test | Red mutation |
|---|---|---|---|---|---|---|
| A1 | ordering | start during a stack stop | generation read before the call; a start creates a new generation | producer inspect before Compose | store + producer test with a start between inspect and insert | read generation after the call |
| A2 | ordering | two operations finish in reverse order | idempotent insert per generation, no update | `runtimeintent.Record` | older and newer generation inserted in both orders, both kept, only the current one acknowledges | upsert with update |
| A3 | cleanup race | row inserted between the candidate read and the delete; daemon clock step | candidates read before the inventory; mismatch or absence deletes only candidate full keys; no ordering | `applyIntents` | seeded obsolete candidate plus a new generation inserted before the delete survives; backwards-clock generation (present and absent) survives; timeout keeps, 404 deletes | delete by container id only; read candidates after the inventory |
| A4 | membership | active members | Compose stop filters | producer selection | fixture with one-off, foreign project, no config hash, unselected service | drop one filter |
| A5 | membership | already stopped members | listing rule incl. working directory | producer selection | exited member attributed by working directory is acknowledged | label-only selection |
| A6 | failed operation | Compose or Docker stop fails | no rows | producers | failing stop and down | record before checking the error |
| A7 | consumers | failed hook without a config-hash label | the sampler counts it for the stack condition; the assigned-user detail limit above stays | sampler | sampler test: hook without config hash gets the project id and a `down` stack state | — |
| A8 | container offers | failed container | Stop next to Start on page and menu | web | component tests | condition ignored |
| A9 | transport parity | Direct and Edge sample | unchanged DTO; owning-host store | sample path | existing real Direct and Edge sample test extended to a generation row | — |
| A10 | migration | existing intents | legacy rows `''`, converted at first sample; frozen baseline model kept in `BaselineModels`, composite model in `Models`, migration manifest/hash entry | migration 010 + `applyIntents` | hub and agent initializer upgrade with legacy rows; conversion on reopen acknowledges a stopped container and drops a restarted one; duplicate generation insert is a no-op | drop legacy rows in the migration |
| A11 | Stop All | exited containers | container-stop path, acknowledged | `system/service.go` | existing Stop All test extended | — |

## Acceptance cells

- K-1 Direct, stop mode `stop`: stack whose only member exits non-zero is red;
  the stack header offers Stop (today only Start); after Stop the member and
  stack are grey; Start restarts the member and its next crash shows red again.
- K-2 Edge, stop mode `stop`: stack with one running and one failed member;
  after Stop both members and the stack are grey (today the failed one stays red).
- K-6 Direct, default stop mode `down`: an all-failed stack offers Stop; after
  Stop the stack is listed grey.
- K-3 Hub-local standalone container that exits non-zero: container page and
  menu offer Stop; after Stop grey; after Start and crash red.
- K-4 Upgrade: a stack stopped on the previous main package stays grey after
  the candidate package migrates; a later start and crash shows red.
- K-5 Assigned user (management-capable assignment), `/stacks/:stackId`:
  assigned stack with a failed member and a failed hook without config hash
  offers Stop in the user stack detail; after Stop both are grey. A stack whose
  only failed member is such a hook is the known limit above (not a cell).
