# Update and deploy clarity (M63)

Decisions for milestone 63 (closing issue #884): #871, #874, #515 and four #880 items ("YAML anchors
block in-place updates", "Update everything after an ambiguous reply", "Minimum image age: name the
cause and tolerate bad values", "Compose-started containers in a stack root are not attributed").

## Steps and order

| Step | Issue | Light | Owner | Done when |
|---|---|---|---|---|
| S0 contract 34 | foundation for S1, S3, S5, S7 | red | main thread | v34 fingerprint with v33 kept, OpenAPI, DTOs, EN/DE keys; mixed-version tests green |
| S1 preparation progress | #871 | red | main thread | B1 rows have red proofs; dialog shows per-service check states on H, D and E |
| S2 per-service pin layers | #874 | yellow | worker | B2 rows; rows with their own layer frames show their own progress |
| S3 self-update layout refusal | #515 | yellow | worker | B3 rows; run, settings card and overlay show the layout text |
| S4 anchors outside the edit path | #880 | red | main thread | B4 rows incl. byte preservation; eligibility equals admission |
| S5 stack-root project-name hint | #880 | yellow | main thread | B5 rows |
| S6 update everything after an ambiguous reply | #880 | yellow | worker | B6 rows |
| S7 minimum-age cause and bad values | #880 | yellow | worker after S0 | B7 rows |

S0 lands on the feature branch before S1, S3, S5 and S7 use its vocabulary. Workers run in their own
worktrees with disjoint paths (S2: `backend/pkg/projects`, `internal/project/lifecycle_pins.go`,
`web/src/features/activity`; S3: `backend/internal/selfupdate`, `internal/system/children/upgrade`
except `fleet*`, self-update web surfaces; S6: `upgrade/fleet*`, `selfupdate/fleet.go`,
`features/settings/sections/UpdateEverything.tsx`, `data/http/fleet-update.ts`; S7: `updater/policy_*`,
`updater/children/policies`, `data/http/update-settings.ts`, minimum-age UI).

## S0 Contract 34

One owning step for every agent-hub wire change of the milestone: `AgentHubVersion` 33 → 34.

- The released v33 fingerprint stays accepted explicitly by both compatibility functions
  (`types/contract/compatibility.go` applies the current fingerprint to every version ≥ 33 today).
  Tests: new hub with a v33 agent (module gate included), v34 agent with a v33 hub (rejected by the
  existing module gate). `docs/compatibility.md` states hub-first rollout.
- Preparation progress (S1): `RuntimeTargetRequest.PreparationKey` (optional UUID), sent only when the
  admitted peer reports contract ≥ 34; agent route `GET /api/environments/0/runtime-target/progress/{key}`
  with its own receiver handler, ingress and credential checks, access entry, route snapshot, the
  runtime path classifiers in middleware and Edge ingress, the runtime command map and the Edge
  allowlist command `runtime.resolve_progress`.
- Hub API (OpenAPI, generated DTOs, no agent requirement): `GET
  /environments/{id}/updater/projects/{projectId}/update-preparation/{key}` returning
  `UpdatePreparation{available, services[{name, state}]}`, `state` ∈ `waiting|checking|update|current|failed`.
- Self-update (S3): activity `messageCode` gains `update.self-unsupported-layout` (shared enum, part of
  the fingerprint). The helper result file's optional `code` is independent of the contract.
- Minimum age (S7): new reasons stay hub-only (policy and scheduler outcome vocabulary) and never enter
  agent payloads; if the enum they need is fingerprinted, they enter v34 here.
- Stack root (S5, only with Q-2 (a)): optional `composeProjectHint` on the project detail; old readers
  ignore it. If the project detail is fingerprinted, it enters v34 here.

Every new enum member gets EN and DE catalogue keys in the same commit and a classification wherever
the web renders the enum (wire-code-catalogue.md).

## S1 Preparation progress in the update dialog (#871)

### Decision (recommended Q-1 (a))
The update keeps its synchronous preflight and its refusals. While the start request is pending, the
dialog lists the selected services and shows each one's check state from a short-lived, in-memory
progress record on the host that runs the preflight.

Rejected: run first with the preflight as a run phase (the issue's proposal). It changes request
identity (the prepared intent is part of the command hash and of retained/held commands), turns every
synchronous refusal into a run outcome (the dialog's whole-stack hint, drift and binding dialogs move
into Activity) and needs a new agent execution path with an old-agent fallback. Rejected: a static
service list without states (no attribution of a failing lookup). Out of scope: immediate
"pull skipped" states for planned rows (#871 comment).

### Rules
- **Key.** The browser adapter keeps its pending-command join and same-key retries. It exposes the key
  of the actual network attempt; only the interactive stack update dialog opts in to read progress.
  A joined call reads the attempt it joined.
- **Record.** `admit` registers a record only when it runs a fresh preflight (not for retained or held
  commands, not for scheduled admissions), bound to environment, project, actor and, for remote hosts,
  the current registration. Rows are seeded `waiting` for the selected services only (whole stack:
  all services with an image).
- **Events.** Explicit per-service events: `checking` before a selected service's registry check and
  before its platform lookup; `update`/`current` after a successful check; `failed` only from an
  attributable per-service lookup failure (registry check error for that service, platform lookup
  error). A row may return from `update` to `checking` during the platform lookup. Unselected services
  emit nothing. Typed refusals (drift, binding, coupling, target changed) and global refusals mark no
  row; the dialog shows them as today.
- **Remote.** The agent's Resolve registers the record under `PreparationKey` with the registration and
  target it validated; the agent read matches both. The hub route checks the viewer's current project
  access, actor, environment and registration before forwarding through `RuntimeSender` (Direct or Edge).
  Agents below 34 get no key; the hub answers `available: false`.
- **Lifetime.** A record lives while its admission context lives (at most the 5-minute admission limit)
  plus 2 minutes after the preflight ends; at most 64 records per process (oldest evicted); at most 200
  rows; reads return copies. Unknown, evicted, expired or foreign keys all answer the same absent shape
  (`available: false`).
- **Dialog.** Polls once per second, starting one second after submit, one read at a time with a short
  budget; drops responses of an earlier attempt or viewer; stops when the start request settles and
  reads once more after a refusal. Absent or failed reads keep today's text ("The host is checking the
  images before the update starts.").

### Break map
| # | Row kind | Case | Decision | Test | Red mutation |
|---|---|---|---|---|---|
| B1.1 | transitional state | hub/agent restart, cold store | absent shape; dialog fallback text | store test + dialog DOM test | return an empty available record |
| B1.2 | external entry | bad UUID; 65th record; 201 rows | 400; oldest evicted; rows capped | three separate assertions | drop each guard |
| B1.3 | identity | other actor, other project, other registration | absent shape, each swapped separately | hub route + agent route tests | skip one binding check |
| B1.4 | late response | refusal after last poll; obsolete poll arrives late | final read marks `failed`; stale response dropped | dialog DOM tests | omit final read / attempt fence |
| B1.5 | new code | state enum, route, Edge command | types, OpenAPI, DTO, EN/DE, classification | catalogue + contract tests | unmap one rendered state |
| B1.6 | transport parity | Direct, Edge, agent < 34 | forward via RuntimeSender; no key below 34 | real Direct HTTP and Edge tunnel tests; v33 omission test | send key to v33 |
| B1.7 | shared read result | concurrent writer and readers | copies | `-race` test + mutate a returned row and re-read | return internal slice |
| B1.8 | retained/held/scheduled | retry joins an admission; policy admission | no new record or reporter | admit tests | register on retained path |
| B1.9 | attribution | selected service fails early then another succeeds; unselected service fails; global refusal | only the failing selected row is `failed`; unselected never shown; global marks none | producer-to-dialog test | "last checking" rule |

## S2 Per-service pin layers (#874)

- Row accumulation is keyed by bound service and pull attempt; run-wide pull totals stay keyed by
  reference; retention stays bounded (existing image and layer caps). Unbound rows keep the Compose
  reference lookup. The five positional segments are unchanged.
- A failed pin pull attempt shows no completed download, also when the daemon sent frames (such as
  "Already exists" for the image digest's short ID) before the error.
- A successful pin pull without layer frames (cached, "Already exists", "Image is up to date") keeps
  meaning "new image" for that service; the row shows the correct outcome without invented layers.
- The 1.19.1 hub-local observation (only the first row showed pin progress) is diagnosed from captured
  pull frames and emitted patches separately. A reporter cause (lost live patches through the
  first-pull-only throttle bypass) is fixed so each bound pull's first progress patch is emitted; a
  daemon cause (no frames for cached layers) is correct behaviour and documented.

| # | Row kind | Case | Decision | Test | Red mutation |
|---|---|---|---|---|---|
| B2.1 | shared key | two services bound to one pin; first pull completes, second fails before frames | second row has no completed download segment; run totals by reference intact | reporter test from the issue | key rows by reference |
| B2.2 | throttle | second bound pull emits frames within the throttle window | a patch with that row's progress is emitted before the final flush | patch-boundary test | first-pull-only bypass |
| B2.3 | cached pin | pull succeeds without frames | row shows the new image, no fake progress | reporter test | treat no-frame pin as not pulled |
| B2.5 | failed attempt | daemon sends "Already exists" for the image digest's short ID, then the pull fails (A3b candidate run) | a failed pin pull attempt shows no completed download | lifecycle test with the real frame sequence | drop the failure reset |
| B2.4 | consumer | real second-attempt metadata into `deploy-services.ts` | row two shows only its own progress; five segments | web test from producer output | leak completed progress |

## S3 Self-update layout refusal (#515)

- The helper's result file gains an optional `code`; the helper writes `update.self-unsupported-layout`
  for the `CodeLayout` refusal of `Replay.DryRun` (its only coded refusal). The reader decodes `code`
  separately, so a wrong type or unknown value never invalidates the record; it accepts only the layout
  code on a matched pre-effect refusal (operation ID and target reference); everything else stays
  `update.self-failed`.
- The hub's remote observer passes an agent's layout code through instead of replacing it with
  `update.self-failed`; agent operation DTO → hub settlement → fleet target and activity.
- The run's `messageCode` and the stored operation `Code` carry the layout code; settings card, overlay
  and run show the catalogue text; card and overlay link the manual steps in `docs/upgrade.md`.
- The layout code has several producers (endpoint, mounts, label paths, helper refusal), so the card's
  image line is conditional ("If the Compose file sets the image directly …") and shows a placeholder
  for the current image reference (AUTO-1).
- Q-3 (a): while the stored operation is a settled pre-effect layout refusal for the running hub
  container (`OldContainerID`), eligibility reports the existing `not-eligible` state with
  `update.self-unsupported-layout`, at the view and at the start boundary. A recreated container (new
  ID) is checked normally again. The card replaces the button with a hint: automatic updates are not
  possible for this installation; the conditional line to use instead,
  `image: ${HUB_IMAGE:-<current image reference>}` with a placeholder (AUTO-1), so later updates work
  automatically if the Compose file set the image directly; the link to the
  manual steps; and that the hub container must be recreated after the file is fixed.
- Compatibility: the specific code appears when the target helper and the running hub both have this
  change; older pairs keep `update.self-failed`.

| # | Row kind | Case | Decision | Test | Red mutation |
|---|---|---|---|---|---|
| B3.1 | external entry | unknown string or wrong JSON type for `code` in a matched result | record valid, `update.self-failed` | observer tests | decode code with the record |
| B3.2 | new code | layout code through helper write → observer → run API | run messageCode is the layout code | integration test | strip the code |
| B3.3 | persisted state | remembered refusal; container replaced | `not-eligible` only while the ID matches | eligibility tests (view + start) | drop the ID comparison |
| B3.4 | remote | agent operation with the layout code | fleet target and activity keep it | hub settlement test | replace with self-failed |

## S4 YAML anchors outside the edit path (#880)

Rule: the in-place writer refuses only what would make the image edit change or lose shared YAML.
- **Edit path** = root mapping → `services` value → service mapping → `image` value. Refused for the
  service (`ServiceSourceError`, reason `shared-image-anchor`): an alias-valued or merge-supplied path
  component; a `<<` key in the root, `services:` or the service mapping; an anchored image scalar (the
  splice could drop the anchor); any alias anywhere (value or key) that points at the image scalar or
  at one of its ancestor mappings (node identity across the document); an alias or complex key on the
  path. Unproved scalar styles on the path stay refused (existing explicit-image checks).
- **Document refusals unchanged:** multi-document files, `include`, `extends`, missing services mapping.
- **Allowed:** `x-` anchors; anchors, aliases and merges in unselected services; aliases and merges
  nested in the edited service's other fields that reference neither the image scalar nor its
  ancestors; an anchored key outside the value span.
- The writer keeps splicing bytes in reverse order; untouched bytes stay identical. A scratch reparse of
  the result must equal the expected model (else refuse). Writer service refusals keep a typed reason
  instead of the generic `unparsable`.
- Eligibility (`lifecycleWriterRefusals`) and admission call the same writer; their unselected-anchor
  cases flip to eligible. Env-write selections no longer run the image writer on a primary file they do
  not edit; mixed selections run it for the image selections only. Agents before this release keep
  refusing the whole document; the hub relays their refusal (no contract change).

| # | Row kind | Case | Decision | Test | Red mutation |
|---|---|---|---|---|---|
| B4.1 | data integrity | anchored file, plain service updated | only the image scalar changes | golden byte test (BOM, CRLF, comments, anchors, aliases, merges, flow mapping elsewhere) | re-encode the tree |
| B4.2 | shared source | image is an alias; image anchored | service refusal | writer tests | allow each |
| B4.3 | ancestor alias | service mapping or `services:` aliased; label/env/key alias to the image | service refusal | writer tests per form | check only the image node |
| B4.4 | merge | `<<` in service, `services:` or root | refusal | writer tests | skip merge check |
| B4.5 | parity | eligibility vs admission | independent expected verdict per fixture, both paths | eligibility + admission tests | bypass the writer on one side |
| B4.6 | env-write | anchored primary, `.env` selection only; mixed selection | admitted; image part checked | lifecycle tests | reintroduce the primary writer call |

## S5 Stack-root project-name hint (#880)

Q-2 (a, recommended): no attribution by directory. The stack detail shows a hint when all hold:
the root selects a base file in a subfolder; the recorded inputs give no explicit name (top-level
`name:` or `COMPOSE_PROJECT_NAME`); containers carry a non-empty `working_dir` label equal to the
cleaned selected base directory and exactly one project label different from the stored name; no other
registered stack owns that project name. Text (observed fact, no claim about who started them):
"Containers in this Compose directory use the project name `<name>`. Docklet uses `<stored>`. Set
`name: <stored>` in the Compose file or `COMPOSE_PROJECT_NAME` in the root `.env`; existing containers
keep their name: stop them with `docker compose -p <observed> down` before you start the stack again,
or the two sets of containers clash." The remedy is verified on the A6 fixture. Inventory,
attribution and lifecycle stay unchanged.

| # | Row kind | Case | Decision | Test | Red mutation |
|---|---|---|---|---|---|
| B5.1 | identity | the name is owned by another registered stack; two conflicting names | no hint | listing tests | skip owner / uniqueness check |
| B5.2 | flat layout | containers in the root itself | no hint, attribution unchanged | test with forced emission | emit for flat layouts |
| B5.3 | parity | agent stack detail; old response without the field | hint from the agent producer renders; absent field renders nothing | producer-to-render test | — |

## S6 Update everything after an ambiguous reply (#880)

- Web: the adapter's request-ID recovery after an ambiguous start reply is extended to 60 s in total
  (the existing first 30 s included), keeping identity fencing, the original error and one POST. A
  matching plan (own request ID) is adopted even when already settled. A different plan only disables
  the control through normal progress and never resolves this start. After 60 s without a match the
  control is enabled again with the original error.
- Hub: a failed registry lookup for an agent target waits like a busy host (`TargetPending`, absolute
  `NextTry`, CAS) and retries every 15 s; the wait budget of 5 minutes spans busy and registry causes;
  the current cause decides the terminal skip code (`host.busy` or `update.check-unavailable`). Plan
  schema stays 1. A restarted driver reads the plan anew, honours the stored times even if downtime used
  the budget, and rechecks identity and permission before effects. An older driver honours `NextTry`
  and may skip on its next failed lookup (documented downgrade behaviour).

| # | Row kind | Case | Decision | Test | Red mutation |
|---|---|---|---|---|---|
| B6.1 | late response | matching plan appears after 30 s; different request ID appears | adopted / not adopted; one POST | adapter tests | 30 s window |
| B6.2 | bounded wait | no match | no reads after 60 s; error shown | controlled-time test | unbounded |
| B6.3 | transient registry error | lookup fails then succeeds; persistent failure | agent updated; skipped with `update.check-unavailable` at budget end | fleet tests | skip on first failure |
| B6.4 | persisted state | restart while waiting | wait resumes from stored times, budget not reset | durable test | reset timestamps |

## S7 Minimum-age cause and bad stored values (#880)

- Rule per producer at its determination point (hub policy executor):
  - `update.minimum-age-young`: every withheld candidate has a known first-seen time and a future
    eligibility time.
  - `update.minimum-age-unknown`: at least one withheld candidate has no usable first-seen age and all
    candidates were withheld.
  - `update.minimum-age-agent`: only after a successful contract read below 26.
  - everything else keeps `update.minimum-age` with its neutral text ("younger or of unknown age"):
    missing or failing contract port, the executor-side allowlist mismatch (`lifecycle_observed.go`),
    stored outcomes from earlier releases.
- The skip classification treats the new reasons like `update.minimum-age` wherever outcomes are
  executed or reconciled.
- Settings › Updates: the web parses the stored value like the backend (`+5` is valid). A genuinely
  invalid value no longer fails the section: the field shows that the saved value is invalid and that
  updates wait as with the 90-day maximum; saving a valid value clears it, and an unrelated edit never
  silently saves 90.

| # | Row kind | Case | Decision | Test | Red mutation |
|---|---|---|---|---|---|
| B7.1 | new code | young, unknown, mixed, old agent, failing port, executor mismatch | rule above at the producer; rendered outcome text | producer + web tests | reclassify one case |
| B7.2 | external data | `abc`, `-1`, `91`, `+5` | warn / warn / warn / valid; valid save clears | `minimum-age.test.tsx` | throw again |
| B7.3 | legacy | stored `update.minimum-age` outcome | neutral text | web test | "younger" wording for the old code |

## Acceptance

Environment: the private DinD sandbox kit with hub-local H, Direct D and Edge E. Cells run on the
candidate package; delta runs repeat only the cells a later commit touches. Latency at the hub origin.

| Cell | Behaviour | Hosts | Runner observes |
|---|---|---|---|
| A1 | update of a stack with ≥ 3 services under a scoped registry delay: the dialog lists the services with per-service check states before the run starts | H, D, E | dialog DOM while the start request is pending (registry log timestamps), then the run |
| A2 | one selected service's candidate lookup fails during the preflight: the refusal shows and the dialog marks that service failed, the others not | H, D | dialog after the refusal |
| A3 | four-service update: each row with its own layer frames shows its own progress; a frame-free successful row shows the new image without invented progress. A3b: two services bound to one pin, second pull fails before frames: its row shows no completed download | H, D (A3b: H) | Activity rows + run metadata, proxy log |
| A4 | hub with a literal image: Update Docklet is refused with the layout text, container and `.env` unchanged; afterwards the button is not offered (Q-3 (a)) | H | settings card, run, container ID |
| A5 | stack with `x-` anchors and an alias in an unselected service updates via the tag writer; untouched bytes identical; an alias image stays refused for that service | H, D | run, file bytes, dialog |
| A6 | stack root with the base in a subfolder, no explicit name, containers started from the root by `docker compose`: the stack shows the project-name hint (Q-2 (a)); the remedy removes it after recreation | H | stack detail |
| A7 | update everything: the start reply is lost and progress reads fail through the first 30 s; a matching plan read afterwards keeps the control disabled and is adopted; one POST | H | browser + hub request log |
| A7b | a transient registry lookup failure for an agent target right after the hub restart recovers within the wait: the agent is updated, not skipped | H + D | fleet plan, agent version |
| A8 | Settings › Updates with an invalid stored minimum-age value loads and warns; a valid save clears it; a policy with a minimum age and a freshly pushed image shows the "younger" reason from a real first-seen row | H | settings page, policy outcome |
| REG | standard regression (reg.mjs) | H, D, E | kit |

Exclusions (final wording after the baseline):
- No X1: the baseline produced the shared-pin failure on main (second pull `image.pull-failed`, row
  still 1/1 completed). A3 includes it as subcase A3b; the runner saves the proxy log before teardown
  to show the second request failed before layer frames, and holds each pull long enough to observe the
  in-flight row separately from terminal counters.
- X2 (A7b only): the baseline's post-restart feed error recovered before the agent phase and did not
  reach the agent manifest resolver. The candidate run gates the exact agent manifest request during
  the agent phase; if that gate cannot be witnessed at the server side, X2 applies: the B6.3 integration
  test must pass in CI and A7b is not counted.
- X3 (S7 old-agent reason): no agent below contract 26 is usable in the sandbox (environment limit);
  the B7.1 test must pass in CI. Effect: no cell.
- Defaults: request budget advisory; delta runs by sub-part; multi-host only where behaviour crosses the
  remote path; exact main as a delta run.

## Kickoff decisions (maintainer)
- Q-1 #871: progress in the dialog.
- Q-2 stack-root containers: factual hint.
- Q-3 after a layout refusal: a hint instead of the button until the hub container is recreated,
  including the `${HUB_IMAGE}` line that makes updates automatic.
