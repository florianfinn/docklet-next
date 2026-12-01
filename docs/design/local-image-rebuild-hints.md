<!--
Source: docklet-next/issues/739
Revision: 2c982038d3673a0ceb21b3c13e30d0ecdb61f769
Retrieved: 2026-12-01
License: Apache-2.0
Deviations: Original design for M52 (#736, #604 M38-D7, #724 items 1 to 3).
-->

# Local images: rebuild hints and update coverage

Design for M52 (closing issue #739), on top of agent contract 28. This note owns
contract 29. It folds the independent design review (findings DR-1 to DR-11).

## Accepted decisions (maintainer kickoff, #739; do not reopen)

- K-1 Threshold: fixable findings of severity High or Critical, plus any fixable
  KEV-listed finding. Not configurable.
- K-2 UI only. No notification event.
- K-3 Derivation in the Go core as a typed wire field, one producer for every
  view, Direct/Edge parity, contract bump on top of 28.
- K-4 #724 items 2 and 3 are in scope; item 4 stays in #724 ("an image-level
  check does not replace a container's own earlier result with an error").
- K-5 The milestone main thread decides the acceptance matrix within #739's
  acceptance, plus cells for #724 items 2 and 3.
- Update and patch eligibility stay unchanged. The advice itself never adds an
  update, pull or patch action. Patch discovery and admission keep their own
  digest-based gates (`image/children/patch/service.go:125-136,624-641`); this
  milestone does not align them with the new provenance rule.

## Starting point (measured 2026-12-01)

- Update state `local` comes from `UpdateType == "local"`, written by the
  image-level read, the legacy snapshot, the Compose service check (only for
  `build:` services with an explicit image) and the native observation gates.
  Blank-image build services were skipped by both the check and configured
  update summary. Other Compose services went to the vendored engine, which
  did not look at provenance.
- A successful image-level `local` result wrote `update.check-unavailable` into
  every container row of that reference, so such containers showed an error.
- Under Docker's containerd image store every image carries a repository digest
  `name@sha256:<index>`, also an image loaded with `docker load`, so the
  repository-digest rule never classifies it as local and its registry check
  fails (measured on Docker 29 hosts with that store).
- Since Engine API 1.53 image inspect reports a daemon-verified `Identity`. Moby
  derives `Identity.Pull` from containerd's `containerd.io/distribution.source.*`
  content labels, which containerd sets on every pull, independent of the Docker
  version. On the measured hosts pulled images carried `Pull`, built images
  `Build`, and loaded images no identity at all.
- Scans are keyed by image ID per host database; findings count only from a
  completed scan, and a failed newer attempt keeps the previous completed items.
  Fixable means a non-empty fixed version; KEV comes from threat intelligence
  and only while it is enabled.
- Remote inventory is produced by the agent and transported by the hub
  inventory proxy, which overlays container origins and replays the last body
  while the agent is unavailable.
- The manual container check matched only full container IDs and answered every
  `unknown` with 503 `update.check-unavailable`.
- The web stack reader requested only the plain project list; the
  `updates=has_update` list additionally returns one row per untracked Compose
  project with a pending update.

## Part A: registry provenance (D7, step S2)

### Rule

```
registrySource(store, inspect, ref):
  store == containerd && apiVersion >= 1.53:
      len(inspect.Identity.Pull) > 0 && <the caller's existing repository evidence>
  store == classic, or apiVersion < 1.53, or store unknown:
      <the caller's existing repository evidence>        // unchanged
```

`false` means `local`. "Existing repository evidence" is each caller's current
test, kept as is: `repositoryEvidence(ref, RepoDigests)` for the image-level
read and the native gates, "any usable digest" for the legacy snapshot. The
Compose service check had no evidence test; it uses `repositoryEvidence` in the
containerd branch only, so its classic behaviour is unchanged.

Callers (each gets the store kind as a parameter):

1. `readImageObservationAt` → local result as today.
2. `inspectLocalImageSnapshotInternal` → `isLocalBuild` as today.
3. `NativeServiceObservation` and `nativeReference` → a typed local outcome that
   their consumers (`policy_observation.go`) map to `local` instead of the 503
   refusal; registry-only preflight semantics stay.
4. `checkProjectServiceInternal`, after the opt-out filter and before the engine
   call: inspect exactly the reference the engine would check (`service.Image`).
   Digest references keep today's path. Not found keeps `not_pulled`. An inspect
   error keeps the engine path. A local result short-circuits like `build:`.

### Store kind

Resolved once per check operation (one `Info` call at the start of a host check,
a project check, a manual check or an image-level read batch), passed down, never
cached across operations. An `Info` failure yields `unknown`, which applies the
unchanged rule, and the next operation asks again. No global cache, so a daemon
restart with a store switch is seen by the next operation.

### Consumer rows of a local image

The image-level read and the local-only check share the same local persistence.
The image row and checked-local consumer rows are saved in one transaction.
Consumers of the reference running the inspected ID get a row keyed by
container ID with `update_type local`, no `last_error`, `has_update false` and
the observation time. For other image IDs, existing checked-local results
keep their original check times and registry candidates are invalidated.
Full-check failure handling stays as described in #724 item 4.

### Local-only observation

- A managed service with `build:` uses the image that deploy resolves through
  `projects.EnsureServiceImage`, including the deterministic tag for a blank
  `image:`. Its service check is local and also requests the local-only image
  observation. Configured service summaries use the same effective reference.
- After its targets, a host check observes each distinct reference of Compose
  containers whose Compose project has no Docklet row. The hub calls the
  producer locally or uses the contract 29 agent endpoint over Direct or Edge.
  These observations add no targets or policies. A failed side observation
  is logged and leaves the target outcome and counters intact.
- A digest reference, failed inspect or registry-backed image yields no
  observation write. The local-only producer never contacts a registry.

### Consequences and limits

- A loaded copy of a registry image on a containerd host is `local`, as on a
  classic host, where `docker load` drops repository digests. It counts as
  checked; no registry read.
- A pulled image re-tagged locally keeps today's behaviour.
- Limit: images that reached a containerd store without distribution-source
  labels (imported with `ctr`, or migrated from a classic store by a tool that
  drops labels) become `local`. The UI shows "Local", not silence. Recorded in
  the design and the compatibility notes.

Rejected: registry-answer fallback (Docker Hub answers 401 for a nonexistent
repository, measured, the same as for a private one); descriptor annotations as a
load marker (undocumented); `Identity == nil` as local without the store and
version gate (classic stores and APIs below 1.53 never report it).

### #724 item 2: manual check of a non-default-platform container

`containerCheckProjection` marks a **proven** platform mismatch explicitly
(a typed flag on its result, set only when the target platform is known, the
observed platform is known and they differ, and no container-specific
observation replaced the result at `policy_targets.go:130`). `CheckPolicyContainer`
returns 200 with the projected `UpdateInfo` (`state unknown`,
`code update.check-unavailable`, `hasUpdate false`) only for that flag and skips
`bookkeepManualPolicyRow`, so stored policy candidates are untouched. Every other
`unknown`, `failed`, `error` or `not_pulled` keeps the 503. Scheduled and host
checks ignore the flag (`update_check.go:144` unchanged).

### #724 item 3: abbreviated container ID

Inside the manual check's inventory target resolution (`manual_checks.go:74-89`),
only container rows take part: an exact full-ID match wins; otherwise a lowercase
hex value of 12 to 63 characters that prefixes exactly one row's `ContainerID`
resolves to that row; zero or several matches, shorter or non-hex input keep 404
`update.target-not-found`. Eligibility checks run after resolution, and the check
uses the resolved full ID. Name lookup (`findContainerTarget`) is unchanged.
The web maps this 404 on a container check to a container catalogue text.

## Part B: rebuild recommendation (#736, step S1, contract 29)

### Wire

```go
// RebuildAdvice recommends rebuilding a local image whose latest completed scan has
// fixable High/Critical or KEV-listed findings. Never an update; absent below contract 29.
type RebuildAdvice struct {
    ImageID         string          `json:"imageId"`
    FindingCount    int             `json:"findingCount" minimum:"1"` // distinct qualifying findings
    HighestSeverity string          `json:"highestSeverity" enum:"CRITICAL,HIGH,MEDIUM,LOW,UNKNOWN"`
    KnownExploited  bool            `json:"knownExploited"`
    ScannedAt       time.Time       `json:"scannedAt"`               // completed_at, legacy scan_time fallback
    ImageCreated    *time.Time      `json:"imageCreated,omitempty"`  // Docker image creation time
    Compose         *RebuildCompose `json:"compose,omitempty"`
}

type RebuildCompose struct {
    Source      string `json:"source" enum:"build,image,external"`
    Project     string `json:"project"`               // Compose project name
    Service     string `json:"service"`
    ProjectPath string `json:"projectPath,omitempty"` // build only: the stack's host directory
}
```

`UpdateInfo.rebuildAdvice *RebuildAdvice` (`omitempty`). A finding qualifies when
it is in the image's latest completed scan, fixable, not ignored, and either High
or Critical or KEV-listed with intel enabled. `FindingCount` counts distinct
(vulnerability, package, installed version) occurrences, as active summaries do.

### Producer

- **Evidence query** (read-only, `vulnerability/children/query`, AUTO-6):
  `RebuildEvidence(ctx, imageIDs) map[string]RebuildEvidence` (count, highest
  severity, KEV flag, completion time, completed platform). One query per 500
  IDs over the completed-scan item join with the ignores of the owning node,
  the fixable predicate and the intel gate. Disabled feature → empty map.
- **Final-envelope decorator** `ImageService.AttachRebuildAdvice(ctx, targets)`.
  Targets are `(holder **UpdateInfo, imageID, platform)`; the decorator keeps
  those with state `local` and a non-empty image ID, queries once, and replaces
  `*holder` with a copy that carries the advice. It never writes into an info it
  did not copy. A known target platform must match the scan's completed
  platform; a scan without a recorded platform qualifies only a target whose
  platform is unknown. The evidence read is bounded by a 2-second deadline; an error or
  timeout leaves the envelope without advice and logs no dynamic content. It runs
  last, on the envelope that is serialised:
  1. image list rows (`service_reads.go:84-87,435-458`; image ID = row ID;
     `ImageCreated` from the summary `Created`);
  2. container list (`container/service_reads.go:251-289`) and container details
     (`service_edit.go:441-458`), after `GetUpdateInfoByContainers`; image ID =
     running `ImageID`, platform = `ImagePlatform`;
  3. project service envelopes after the summary merge
     (`project/service_mutations.go:625,706,750-814`, update-only endpoint
     `project/handler.go:567-573`, discovered rows `listing/service.go:438-478`):
     only `ServiceUpdates[service]`, image ID and platform = those shared by all
     of the service's runtime containers, platforms compared canonically
     (`linux/arm64` equals `linux/arm64/v8`). Replicas on differing image IDs or
     platforms → no advice; discovered rows mark such a service when they
     collapse its replicas. The dashboard's pending count reads no advice.
     `UpdateInfoByRef` never carries advice.
  `ImageCreated` for 2 and 3 comes from one `ImageInspect` per advised image.
- **Out of the decorator, by design:** control replies (image-check DTO
  `types/imageupdate/image_update.go:154`, `ReadMultiple`, the pull follow-up, the
  manual check response, the project check response at `service_part3.go:152`).
  They carry no advice; the web refetches inventory after them. Candidate,
  notification and scheduled-update payloads never read advice.
- **Authorization.** Advice is vulnerability data. The hub sets a new header
  `X-Docklet-Vulnerabilities-Hidden: 1` on every forwarded request whose caller
  lacks `vulnerabilities:read`, next to the peer-names header; the agent's
  credential middleware turns it into a context flag; locally the access
  middleware sets the same flag from the caller's permissions. The decorator
  attaches nothing when the flag is set. The inventory snapshot key includes the
  flag for every inventory suffix, so a restricted caller never receives a body
  produced for an administrator, live or replayed. The assigned-project list of
  simple users strips advice and has no snapshot: during an agent outage it
  fails closed with `access.unavailable`. Agents up to contract 28 never
  emit advice, so they need no header support.
- **Compose mapping**, attached only in container details, from Docklet-owned
  data only (no model load, no label path, no file read):
  - The container's Compose project label names a Docklet project row, and the
    container's configured image reference, normalised, is one of the build
    outputs that row recorded from the project's own model
    (`build_image_refs_json`), or the deterministic deploy tag for its recorded
    Compose-default build output → `source: build`, `project`, `service` and
    `projectPath` = the row's directory as seen on the host. The directory must
    exist and, where a path mapper is configured, translate; the translation
    only reads and never creates the projects root.
  - Same row, image reference among the row's recorded image references →
    `source: image`.
  - No matching row, an image reference the row does not record, or a build
    stack whose directory is gone or cannot be translated → `source: external`
    with project and service from the labels, no path.
  - No Compose labels → no `compose`.
  Project and service names are validated (Compose rules
  `[a-z0-9][a-z0-9_-]*` and `[a-zA-Z0-9][a-zA-Z0-9_.-]*`, at most 63 and 255
  characters); a name that fails validation drops `compose` entirely. The
  command is guidance for the stack's current definition; it does not replay
  the inputs the container was created with.

### Stale scan

A scan is evidence only for its own image ID (and platform). After a rebuild the
tag points to a new image ID without a scan, so it shows no advice until scanned;
a container still running the old image ID keeps the advice for what it runs. No
age cutoff: the scan is dated evidence about an immutable image. Advisory data can
change after the scan in either direction, so the detail shows the scan time and
says the scan found fixes, not that a rebuild is guaranteed to pick them up; a new
scan replaces the evidence.

### Direct/Edge and old agents

The producer runs where the data lives (hub for H, agent for D and E); the hub
transports it unchanged through the inventory proxy, the typed origin overlay
(which must preserve `rebuildAdvice`) and snapshot replay. Agents up to 28 omit
the field; the UI shows plain `local`.

### Web

- Decoding: `rebuildAdvice` is optional; an invalid advice object is dropped and
  the base row stays readable.
- Visual `local-advice` (state `local` with advice): warning tone, own icon,
  "Rebuild recommended" / "Neubau empfohlen", in every chip path
  (`update-indicator.tsx:39`, `update-panel.tsx:309`, `ImageUpdate`). Pending
  counts stay state-based (`domain/updates.ts:54-76`): advice is never pending.
  Stack chip priority: below real updates and errors, above `local`.
- Detail (image detail, container page, container inspector): count, highest
  severity, KEV badge, scan time, image creation time. By source:
  - `build`: two lines as copyable text, built only from validated fields:
    `docker compose --project-directory <path> -p <project> build --pull --no-cache -- <service>`
    and `docker compose --project-directory <path> -p <project> up -d --no-deps -- <service>`
    (path single-quoted). The text says to run it on the host of the stack.
  - `image`: "This service uses a prebuilt image; rebuild or reload it from its
    source."
  - `external`: "This container belongs to Compose project <project>, service
    <service>. Rebuild it with a fresh base image from the files it was created
    with." The text makes no claim about whether Docklet tracks the project.
  - no `compose`: generic text.
  - While the inventory is stale (agent unavailable, replayed body) the advice
    stays visible with its scan time, and the command lines are hidden.
  - Link to the security page only when the caller has the security capability.
- Manual check: the adapter returns the result state; a 200 with state `unknown`
  shows "Not checked: the container's platform differs from the host default".

## Part C: runtime-only stacks in Stacks → Updates (#724 item 1, step S4)

- A separate query, enabled only while the selected status filter is `updates`
  (also when preselected through `/stacks?status=updates`), issues
  `projects?updates=has_update` per visible online host with the reader's
  pagination and per-host failure isolation. It is not part of the shared
  inventory read; leaving the filter or changing the host scope drops its rows,
  and late responses for an old scope are discarded.
- Rows with `isDiscovered: true` become `runtimeOnly` stacks unless a tracked
  stack on the same host has the same normalised Compose name; tracked stacks
  always win.
- Runtime-only rows: marked "Runtime only" / "Nur zur Laufzeit"; the name is not
  a link; each service links to its container on that host; no selection
  checkbox, no select-all participation, no hide action, no row menu, no bulk
  item, never persisted in selection or hidden lists.
- Simple users do not receive discovered rows (assigned-stack scope is enforced
  by the existing project route; the snapshot key includes the peer-names flag).
- Out of scope (follow-up candidate): counting runtime-only updates in the
  dashboard updates chip.

## Contract 29 (owned by S1)

- `types/image/image.go`: `RebuildAdvice`, `RebuildCompose`,
  `UpdateInfo.RebuildAdvice`.
- `scripts/agent-contract.mjs`: hash the `ImageUpdateInfo` schema together with
  every schema it references (traverse `$ref`s), so a nested change alters the
  fingerprint.
- `types/contract/agent.go` (29, new fingerprint), `compatibility.go` (frozen
  `AgentHubV28Fingerprint` in both `AgentCompatible` and `ModuleCompatible`),
  `compatibility_test.go`, new `testdata/agent-hub-v29.json`,
  `scripts/provenance.json`.
- Current-version assertions (recheck after contract 28 merges):
  `backend/api/history_contract_test.go`, `tests/openapi-drift.test.mjs`,
  `tests/container-host-contract.test.mjs`, `tests/volume-backup-contract.test.mjs`,
  `types/contract/{active_summaries,container_host,images,minimum_age,modules,notification_version,proxy_v20,recovery,self_update}_test.go`.
- `GET /environments/{id}/image-updates/check-local?imageRef=…` and Edge
  command `image_update.check_local` use the existing image-check response.
  Remote dispatch requires agent contract 29.
- `api/openapi.json`, `web/src/api/generated/schema.ts`.
- Docs: `docs/compatibility.md` (row 29, limits of Part A), `docs/design/api-contract.md`
  (advice field, vulnerabilities-hidden header, manual check 200 `unknown` and
  abbreviated IDs as hub-only behaviour), `docs/design/README.md`, this note as
  `docs/design/local-image-rebuild-hints.md` with reserved example names only.
- Minimum agent version stays 18; Edge protocol stays 1; no migration.

## Break map

| # | Row kind | Case | Decision | Entry boundary | Test (real transport?) | Red mutation |
|---|---|---|---|---|---|---|
| A1 | external data entry | containerd ≥1.53, loaded image (no `Identity`) | local, no registry read | `registrySource` via `read_projection.go:92`, `service_part2.go:91`, `service_part3.go` new gate | decoded inspect JSON (captured from the sandbox) through all three producers against a registry double that records requests: local result, zero registry requests | drop the identity branch → registry double sees a request and the result is error |
| A2 | external data entry | containerd ≥1.53, pulled image (`Pull`) | registry-backed, unchanged result | same | same producers with a succeeding registry double: dispatch and the unchanged `version`/`current` result | ignore `Pull` → local, assertion fails |
| A3 | external data entry | classic store; API 1.52 on containerd; unknown store; legacy unmatched-digest case | today's rule per caller | store gate | separate table rows per gate and caller | remove each gate independently → its row fails |
| A4 | external data entry | `Identity` with only `Build` | local | `registrySource` | table row through the Compose producer | count `Build` → registry request recorded, red |
| A5 | transport parity | all-hosts check: loaded image on a managed Compose service and on a standalone container, H, D (HTTP) and E (tunnel) | each target succeeds, run not partial | `policy_service.go:130`, `policy_targets.go:143-163`, `update_check.go:140-163` | hub check through the real Direct HTTP proxy and the Edge tunnel harness to agent handlers backed by a fake daemon; managed and standalone separately | revert the Compose gate → managed target failed; revert the consumer-row change → standalone row error; each red alone |
| A6 | persisted transitional state | earlier error rows (project service, image row, container rows of the image ID, a container row of another image ID) | rewritten local; other ID keeps invalidation for non-local rows | `checkProjectServiceInternal`, `saveLocalObservation` | seed rows, run the check, assert stored rows and the next emitted projection | keep old invalidation → container row error, red |
| A7 | resource read | store kind per operation | one `Info` per operation; failure → unknown → old rule, retried next operation; store change seen next operation | operation start | fake daemon counting `Info` calls, failing once, switching store | cache globally → store-switch test red; drop fallback → failure test red |
| A8 | new route behaviour | manual check: proven mismatch / ordinary unknown / container observation overriding the mismatch / own platform | 200 unknown + candidates kept / 503 / own result / own result | `policy_targets.go:125-140`, `manual_checks.go:102-132` | route test with the remote check through the real proxied GET (Direct) and a seeded eligible policy with stored candidates | revert to 503 → status red; call bookkeeping → candidates wiped, red; flag on ordinary unknown → 503 control red |
| A9 | external data entry | full ID; unique 12-hex prefix; ambiguous prefix; unmatched valid prefix; 11 chars; non-hex | exact / resolve / 404 / 404 / 404 / 404; resolved full ID dispatched | `manual_checks.go:74-89` | handler test on deterministic inventory, asserting the dispatched ID | accept any prefix → ambiguous resolves, red; skip exact-first → red |
| B1 | external data entry | fixable High; fixable Critical; unfixable Critical; ignored High (same env); High ignored in another env; same CVE in two packages | advice / advice / none / none / advice / count 2 | `RebuildEvidence` | store test on a migrated SQLite DB | negate threshold, fixable filter, ignore filter, env scope individually → each red |
| B2 | external data entry | fixable Medium KEV with intel on / off; High control | advice / none / advice | intel gate | store test | ignore the setting → red |
| B3 | persisted transitional state | first attempt failed; success then failed refresh; success then running refresh; legacy row with only `scan_time` | none / earlier items / earlier items / advice with `scan_time` | completed predicate | drive real attempt transitions (`attempts.go`) | drop the completed filter or use the attempt time → red |
| B4 | identity change | tag moves to a new image ID; old container keeps running | image row of the new ID: none; container: advice for its running ID | decorator targets in image list and `GetUpdateInfoByContainers` path | real inventory producers with a fake daemon after the tag move | key by reference → red |
| B5 | state gate | `version`, `rebuild`, `current`, `error`, `unchecked`, `unknown` with qualifying findings | never advice | decorator | table test | drop the `local` gate → red |
| B6 | new wire field | absent, valid, invalid nested advice; v28 agent | field optional; v28 compatible in both functions | contract scripts, decoders | contract tests incl. a nested-property mutation changing the fingerprint; v28 registration over Direct and Edge; web decoder keeps the base row | revert `$ref` traversal → nested mutation leaves fingerprint unchanged, red; drop v28 freeze → compatibility red |
| B7 | consumer writes shared read result | one `*UpdateInfo` shared by two consumers with different image IDs; project merge copies | copies only; no leak to `UpdateInfoByRef`, replicas or other rows | decorator, project merge | test sharing one pointer deliberately; project list/detail test asserting by-ref and replica cases | write in place → second consumer carries advice, red |
| B8 | transport parity | container list/details, image list, managed and discovered project rows from D and E; origin overlay; snapshot replay | same advice as local | `inventory.go:103-122`, `container/origin.go:56` | through the real inventory proxy (Direct HTTP, Edge tunnel harness) with agent-produced bodies, then replay | overlay drops unknown fields → red |
| B9 | external data entry | container details: image recorded as a build output of the named Docklet stack, recorded as an image service, not recorded, labels without a Docklet stack, stack directory gone, invalid names, no labels | build with path / image / external / external / external / no compose / no compose | container details mapping | handler test with real project rows and loaded models | map by label path → external case gets a path, red; skip validation → invalid name passes, red |
| B10 | failure isolation | evidence query fails, times out, feature disabled | inventory succeeds without advice within the bound | decorator | real image/container/project handlers with a failing and a blocking store | propagate the error → handler fails, red; no deadline → test exceeds bound, red |
| B11 | UI must not mislead | advice chip, detail, counts, actions | no pending count, no advice-driven pull/update action; existing pull affordances unchanged | web visual, counts | inventory JSON through `update-mapping.ts` into chips, details, dashboard count, `host-check-action` count, EN and DE | map advice to pending → count assertion red; render command while stale → red |
| B12 | authorization | caller without `vulnerabilities:read`, live and replayed, local and Direct/Edge | no advice | header, context flag, snapshot key | admin read then restricted read (live) and restricted replay after agent loss | drop the header or the key part → restricted read gets advice, red |
| A10 | web behaviour | manual check 200 `unknown`; container 404 | "Not checked" text; container wording | adapter, button | real HTTP fixture path | drop state in the adapter → "No update", red; swap the catalogue mapping → red |
| C1 | external data entry | discovered rows: malformed, `~` ID, tracked name collision on the same host, same name on another host | dropped / dropped / tracked wins / both shown | web reader | reader test with production-shaped rows | let discovered win → red |
| C2 | scope gate | filter off, preselected by URL, leave filter, scope change with late response | no request / request / rows gone / late rows discarded | Stacks page query | page test | always enable → request asserted absent, red |
| C3 | action isolation | runtime-only rows in select-all (list and hosts layout), hidden rows, bulk, row menu, links | excluded everywhere; service links go to containers | StacksPage, StackRow | page regression selecting all in both layouts, entering and leaving Updates | route the row through selection → bulk item count red |
| D1 | external data entry and transport parity | managed build-only service with containerd Build identity | effective deploy ref is local in project, image and container observations | project check and configured inventory reads | `TestComposeLocalObservationsHubDirectAndEdge` | omit effective ref or local observation and lose the service or inventory state |
| D2 | external data entry and contract boundary | CLI Compose project without a Docklet row or an existing working directory | one local-only check per distinct ref, unchanged run plan and outcome, no write for pulled refs, no request to agents below 29 | host check and image-check agent route | `TestComposeLocalObservationsHubDirectAndEdge` | suppress side observation or remove contract admission |
| D3 | persisted metadata | legacy Compose-default build reference with deterministic runtime tag | build mapping and translated path for the recorded output | project mapping in container detail | `TestRebuildComposeUsesOnlyDockletProjects`, `TestContainerDetailsMapTheManagedBuildStack` | remove deterministic tag matching |
| R3 | identity change and transport parity | a tag moves while the list shows the old running image ID and inspect still shows the configured ref | old check and scan time survive before and after the next local-only observation | container list and detail lookup | `TestRebuildAdviceFollowsTheRunningImageAfterATagMove`, `TestRebuildAdviceRealAgentInventoryDirectAndEdge` | remove image ID projection or invalidate the old local consumer row |

## Decisions (main thread, posted on #739)

- AUTO-1 Provenance rule of Part A (containerd ≥ 1.53: pull identity required).
- AUTO-2 Stale scan = scan of another image ID or platform; no age cutoff.
- AUTO-3 Advice on `UpdateInfo` at the final envelope; Compose mapping only in
  container details.
- AUTO-4 Runtime-only stacks only under the Updates filter, read-only rows.
- AUTO-5 Abbreviated IDs: 12 to 63 lowercase hex characters, unique prefix.
- AUTO-6 One read-only evidence query in the vulnerability query package.
- AUTO-7 Copyable commands only for Docklet-managed projects with a `build:`
  service; other Compose containers get named guidance without a command, and
  no label-provided path is read.
- AUTO-13 The Compose mapping uses only the Docklet project row and the image
  references its model recorded, compared as strings with the container's
  image reference; the command carries no file arguments.
- AUTO-14 Replica platforms are compared canonically.
- AUTO-15 The assigned-project list keeps failing closed during an agent
  outage; it has no snapshot to replay.
- AUTO-16 The advice path resolves the host mapping read-only.
- AUTO-8 Advice is hidden from callers without `vulnerabilities:read`
  (header and snapshot key as for peer names).
- AUTO-9 Container rows of a local image are written as checked local for the
  inspected image ID instead of invalidated with an error.
- AUTO-17 Managed builds and untracked Compose containers use the local-only
  producer. A managed build accepts the deterministic deploy tag in its advice
  mapping. Docker list rows that show the running image ID after a tag move
  retain the checked-local result and present that ID as the observed reference.

## Acceptance

Sandbox hub with Direct and Edge agents; the cells and the exclusion rule are
recorded on the closing issue.
