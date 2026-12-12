<!--
Source: docklet-next/issues/816, docklet-next/issues/817
Revision: 3141b24b01cae3b0ca23ea0a12e9f2d32163f353
Retrieved: 2026-12-08
License: Apache-2.0
Deviations: Original design for M56 (#816, #817).
-->

# Image drift and Rebuild and deploy

Design for M56 (#816, #817), on top of agent contract 30. This note owns
contract 31. It folds the independent design review (DR-1 to DR-8 blockers,
nonblocking N-1 to N-7).

## Starting point (measured 2026-12-08)

- Docklet resolves a stack's Compose model with the `.env` beside the Compose
  file and the `COMPOSE_ENV_FILES` entries it declares. Entries that escape the
  project directory are skipped (`pkg/projects/custom_labels.go`
  `resolveComposeEnvFilesInternal`). A `.env` that is a symlink to a file
  outside the project is read.
- A stack deployed by an external tool with image variables from another env
  file therefore resolves to the variable fallback. On a live hub (1.15.0) two
  services declared `image: ${X_IMAGE:-app-x:latest}` plus `build:`, the
  containers ran `ghcr.io/…:sha-…`, and Docklet reported update state `local`
  ("built locally") for the fallback reference.
- `BuildConfiguredUpdateInfo` (`internal/project/service_mutations.go`) maps
  each service to its configured `service.Image`.
  `ConfiguredRuntimeServiceUpdateInfo` (`children/details/service.go`) drops
  replicas whose running reference differs, without saying so. The web mapper
  (`data/http/inventory-mapping.ts`) drops them as well.
- The raw Compose source already tells whether a service's `image:` contains a
  variable. `referenceBindingFailure` / `modelBindingFailureIn`
  (`lifecycle_binding.go`) read the primary document and name the variable.
- A successful runtime-admitted deploy captures a deployed baseline. That
  snapshot holds each service's deployed reference and image ID
  (`lifecycle_baseline.go`).
- Deploy, redeploy and stack updates run through `ExecuteRuntime`
  (`internal/activity/runtime_executor.go`). This happens after durable
  admission (`runtime_admission.go`): the caller gets 202, and a refusal in
  `PrepareDeployPoint` / `PrepareImageLifecycle` settles the runtime receipt
  as failed. It does so before any lease, lifecycle run row, restore point,
  pin or container change. Pattern: `requireRecordedAttribution` (#724),
  tested in `runtime_attribution_test.go`.
- The source-edit update `UpdateProjectServiceImages`
  (`service_workspace.go:461`) saves new tags, then runs
  `UpdateProjectServices` outside the runtime lifecycle.
- The stack stop button sends `down` (Shut down, removes containers) or
  `stop-containers` (keeps them), depending on the hub stop mode
  (`StackHeader.tsx`).
- A deploy builds only when the image is missing, the pull fails, or the
  service has no `image:` (`DecideDeployImageAction`). The build request takes
  `Pull`/`NoCache` from `svc.Build` only (`pkg/projects/build.go:214`). The
  deploy body's `pullPolicy` accepts `missing|always|never`. `build` is
  refused by the binding tag, runtime admission (`runtime_command.go`) and
  `NormalizeDeployPullPolicy`. The web client sends only `never`. The
  `/build` endpoint exists but has no web caller, deploy point or receipt.
- Compose v5.6.0 recreates a service whose image digest label changed
  (`RecreateDiverged`, `mustRecreate`), so a same-tag rebuild is recreated
  without `forceRecreate`.

## Part A: image drift (#816)

### Decision

Drift means the running image comes from somewhere Docklet cannot see. Edits
of literal references, and of assignments in the stack's owned `.env`, are never
drift. Editing a Compose default (`${VAR:-default}`) counts as drift and needs an
explicit acceptance or an assignment in the owned `.env`. A service is **in
drift** when all of the following hold:

1. its `image:` in the raw Compose source contains interpolation, including shapes
   that cannot be rewritten;
2. at least one of its containers, running or stopped, was created from a
   reference R that differs from the reference C the effective model resolves;
3. R differs from Docklet's latest deployed baseline for that service, no
   baseline exists, or the image expression did not use only values supplied
   by Docklet-loaded interpolation inputs.

Condition 1 excludes literal references: Docklet reads those itself, so any
difference is an intentional edit that is not deployed yet. Condition 3
excludes edits to assigned or explicitly empty values in the owned `.env` after
Docklet deployed the old value. The owned `.env` is the regular, unlinked
`.env` directly in the stack directory: the root `.env` (M59) or the `.env`
beside the Compose file in a single-folder stack. A linked `.env` counts as
external. Source
attribution comes from the effective model's loaded inputs, not a file search.
Unset variables, selected defaults, empty values with `:-`, ignored sibling
files and recorded or external env-file values give no baseline exemption.
For multiple substitutions every value must come from a loaded owned input;
unresolved expression shapes conservatively give no exemption. Build-only
services without `image:` can never drift.
This removes the Compose default-name question (DR-1).

- **One producer.** `ProjectService.imageDrift(ctx, project, model)` returns
  `service → []distinct running references`, sorted and bounded to 4 with a
  truncation flag. Both the read path and the guard call it.
- **Container acquisition (DR-2).**
  - Containers come from the same attribution the project detail path uses:
    Compose project label plus working directory of the loaded project. Every
    state is included; orphans of services not in the model and one-off
    containers are ignored.
  - R is the summary `Image`. When that is ID-like (`sha256:…`, hex), R falls
    back to container inspect `Config.Image`, as `details/service.go` does
    already.
  - If R stays ID-like after inspect, the container proves nothing and is
    skipped.
  - A listing or inspect error fails the guard with that error. It does not
    pass.
- **Comparison.** References are compared after normalisation: registry and
  `library/` filled in, tag defaulted to `latest`, digest kept.
- **Read path.**
  - `ServiceUpdateInfo` gets `runningImageRefs []string` and
    `runningImageRefsTruncated bool`, both omitempty and set only for a
    drifted service.
  - The configured `updateInfo` of that service is left out, so a stale
    `local` or digest result for the fallback no longer surfaces. Aggregate
    counts skip it.
  - Both list and detail producers use it, and so does the web mapper (N-1).
  - Running references are not update-checked in this milestone, because no
    Docklet action could apply such an update.
- **Guard (DR-3, N-3, N-4; K-1 warn and confirm).** Every path that runs
  Compose up on a stack, except restore, refuses with `compose.image-drift`
  (409) when a service it would create or recreate is in drift and the request
  does not carry a matching acceptance:
  - `PrepareDeployPoint`, right after `requireRecordedAttribution`, which
    covers deploy, redeploy, start, record baseline ("Deploy now") and
    Rebuild and deploy;
  - the `update` kind of `PrepareImageLifecycle`, which covers stack updates
    and scheduled updates via `policy_execution.go`;
  - `UpdateProjectServices`, which covers the source-edit update path.
    `SaveProjectServiceImages` runs after the guard, so no tag is saved.
  - **Scope rule** (one function, `imageDriftScope`): a selection counts with
    its `depends_on` dependencies (Compose recreates diverged ones), every
    service depending on a member with `restart: true`, and namespace
    dependents, to a fixpoint; a selection still enables its profiles. An
    empty selection, a whole-stack update and every deploy count the whole
    stack, because they deploy the full model. Lifecycle updates keep this
    rule although they prune unselected services: their baseline gate compares
    every service's running image, so any drift refuses them anyway, and the
    drift refusal names the reason more precisely (#825 item 1).
  - Behaviour for deploy-type requests: admission answers 202. The runtime
    receipt settles failed with the code before any lease, lifecycle run row,
    point, pin or container change.
  - Behaviour for updates (AUTO-3): the existing typed preflight refuses with
    HTTP 409 and no activity, as for every other update preflight refusal.
    Drift is checked before the baseline, so a stack deployed outside Docklet
    without a baseline names drift and its remedy. A scheduled update records
    the bounded policy outcome with the code and changes nothing.
  - The receipt carries the code only, not the drifted services (AUTO-1).
    The web takes the services from the stack read (`runningImageRefs`),
    refreshes that read after a `compose.image-drift` failure, and opens the
    confirmation with the fresh drift.
- **Acceptance (K-1).** `DeployOptions.imageDriftAccepted` lists
  `{service, runningImageRefs}` the operator confirmed (≤ 32 entries). The
  guard passes only when every drifted service it would recreate is listed
  with exactly its current running references. A drift that changed after the
  confirmation refuses again with fresh details. The flag needs Full access,
  like `pullPolicy`. Stack updates (manual and scheduled) and the source-edit
  path carry no acceptance and keep refusing. An update recreates only the
  updated services, so a sibling's drift blocks it only if Compose would
  recreate the drifted service.
- **Restore is not guarded.** A point pins references Docklet deployed itself.
  The existing identity, file, external-input and pin checks stay enforced.
- **Remedy text** (catalogue): the running containers use image values that
  differ from the definition, for example after a deploy with another tool or
  another `.env`. If the variable is set outside the project, make it visible
  to Docklet with a `.env` in the stack root or beside the Compose file
  (a symlink is allowed). Then deploy with definition images, or choose
  **Shut down** and deploy again (DR-7).

Rejected alternatives:
- Treating every mismatch as drift (K-2). This would block every intentional
  image edit.
- A per-stack extra env file setting. It adds new surface, and the symlink
  already works.
- A plain boolean override. It would also accept a drift the operator never
  saw.
- Update-checking running references. There would be no action to apply the
  result.

### Web

- Stack update popover and update dialog rows always show the service name.
  The version span truncates first; the name keeps a minimum width.
- A drifted service row reads "Runs a different image" with the running
  reference(s). It replaces "Update not offered: built locally" or "image set
  via variable" for that service.
- The stack detail shows a warning callout with the remedy while any service
  is in drift.
- Deploy, Redeploy, Start, Deploy now and Rebuild and deploy on a stack whose
  read shows drift open a confirmation first. It shows the services, running
  and definition images, and the remedy. **Deploy with definition images**
  sends the acceptance; Cancel sends nothing.
- A failed run with `compose.image-drift`, from a drift that is new or changed
  since the read, refreshes the stack read and shows the same dialog with the
  fresh drift. Confirming resends exactly the refused request: the run's own
  intent (Rebuild and deploy), otherwise the last command and options this
  browser sent for the stack (for example Deploy now with `pullPolicy:
  never`). A refusal this browser did not send offers the remedy only.
- A drift with more than four running references cannot be confirmed
  (AUTO-2): the dialog shows the remedy only.
- Build hint (#855, contract 33): a drifted service with a `build:` section
  whose definition image is missing on the host carries
  `definitionImageBuild`. The confirmation then says that the deploy may build
  the image from source instead of using the running images. The inventory
  producer inspects only the definition image of drifted build services; an
  inspection error reports no hint. Agents before contract 33 omit the field,
  so their hosts show no hint.

## Part B: Rebuild and deploy (#817)

### Decision

A stack action **Rebuild and deploy** runs one runtime-admitted deploy with
`pullPolicy: "build"`. It gets the deploy point, run receipt, progress and
baseline capture of a normal deploy. No separate build call is made.

- `build` is accepted in the `DeployOptions` binding, runtime admission and
  `NormalizeDeployPullPolicy`.
- **Services with `build:`** always build under the explicit `build` override,
  even with their own `pull_policy`. The operator asked for it.
- **Every other service** keeps the decision of a normal deploy: its own
  `pull_policy`, otherwise `missing`, so an absent image is pulled (DR-4,
  answer to review question 2).
- **Base images:** the coordinator sets `Pull = true` on the build request for
  this deploy. The layer cache is kept, and a newer base image invalidates the
  affected layers. No-cache is not offered.
- `forceRecreate` stays false. Compose recreates services whose image digest
  changed.
- The whole stack is the scope; there is no service picker.
- Access: as for redeploy. A `pullPolicy` key already requires Full access
  (`access/decision.go`).
- **Remote (DR-5).** Before transport, the hub checks the freshly admitted
  session with `AgentAdmissionAllows(…, 31)`, as `runtime_sender.go:164` does
  for contract 30, for Direct and Edge. Below 31 it refuses with a new code
  `deploy.rebuild-unsupported-agent` (409) and sends no traffic.
- Drift: Part A's guard refuses a drifted stack before any build.
- **Restore points (DR-8):** the deploy point exists only when the stack has a
  usable baseline. The confirmation text says whether a restore point will be
  kept and why not, from `ImageBaselineStatus`.
- **Effect boundary:** a deploy marks its deploy point's effect and
  invalidates the baseline in the `BeforeCreate` hook, after image
  preparation and right before Compose up. A run that fails during pull or
  build therefore keeps the baseline usable and leaves its point unused.

### Web

- `hasBuildDirective` (list and detail) and `buildServices` (names, sorted,
  from the compose read the stack detail already loads) are mapped into the
  web stack domain. The action appears only when `hasBuildDirective` is set. It honours `redeployStack` capability, busy, stale and run
  locks like Redeploy.
  - Stack detail: in the Redeploy dropdown.
  - Stack row: in the row menu.
  - Update dialog and stack notice: the "Update not offered: <service>: built
    locally" reason stays, followed by a **Rebuild and deploy** button.
  - M52 rebuild advice: the command text gains the same button when the advice
    maps to a stack.
- Confirmation (one step): the build services by name (falls back to "all
  build services" when the compose read is unavailable), the note that base
  images are pulled, and the restore-point availability (a loading line while
  it is read). Then the normal deploy progress runs.
- `StackDeployOptions` becomes `{ pullPolicy: "never" | "build" }`. Any other
  value is rejected.

## Contract (contract 31, owner: step S1)

- `types/`: `ServiceUpdateInfo.runningImageRefs`,
  `runningImageRefsTruncated`; `DeployOptions.pullPolicy` adds `build`;
  `DeployOptions.imageDriftAccepted` (part of the canonical request digest
  and gate key when present); `Details.buildServices` (≤ 64);
  failure codes `compose.image-drift` (code only) and
  `deploy.rebuild-unsupported-agent` (also an activity message code, refusal
  gate code and documented in `api-contract.md`); `AgentHubVersion` 31;
  contract 30 agents stay compatible through their frozen fingerprint.
- Checked-in OpenAPI (`api/`) regenerated with `scripts/openapi-contract.mjs`.
  Generated TypeScript (`web/src/api/generated/schema.ts`) is regenerated, as
  are the v31 agent contract fixture (`scripts/agent-contract.mjs`) and the
  fingerprint.
- Code registration: everywhere `compose.env-attribution-unavailable` is
  registered (`runtime_image_boundary.go`, `runtime_executor.go`,
  `lifecycle_recovery.go`), the scheduled-policy outcome reasons, the web wire
  catalogue (`wire-catalogue-errors.ts`), and en/de messages.
- Producer-to-schema test: a real producer response with drift validates
  against the generated schema.

## State and lifecycle

No new persisted state. Drift is computed from the model, raw source, baseline
and live containers on every read and every guard call. A refused request
leaves only its failed runtime receipt or policy outcome. Rebuild and deploy
persists what a deploy persists.

## Break map

| # | Row kind | Case | Decision | Entry boundary | Test | Red mutation |
|---|---|---|---|---|---|---|
| A1 | external data | summary Image ID-like after same-tag rebuild | inspect `Config.Image`; still ID-like → skip | `imageDrift` acquisition | unit with fake inspect: moved tag hides nothing, ID-only skipped | skip ID-like without inspect |
| A2 | external data | `postgres:16` vs `docker.io/library/postgres:16`, digest refs | normalised equality | comparator | table | raw string compare |
| A3 | external data | literal `image:` edited, not deployed | no drift | variable predicate | unit | drop condition 1 |
| A4 | external data | variable edited in Docklet `.env` after a Docklet deploy | no drift (R = baseline) | baseline condition | unit with baseline | drop condition 3 |
| A5 | external data | external deploy with variable from outside, no baseline | drift | `imageDrift` | unit + real model load from fixture dir | — (positive) |
| A6 | external data | mixed replicas, orphans, one-off containers | distinct refs ≤ 4 + flag; orphans/one-off ignored | `imageDrift` | unit | count orphans |
| A7 | external data | list/inspect error | guard fails, no pass | `imageDrift` | unit | swallow error |
| A8 | persisted transitional | refusal | receipt failed with code + details; no lease, run row, point, pin, container change | `PrepareDeployPoint`, `PrepareImageLifecycle`, `UpdateProjectServices` | extend `runtime_attribution_test.go` pattern per path | move check after point / after save |
| A9 | transport parity | local, Direct, Edge | same code and details | `ExecuteRuntime` | extend `TestRuntimeAttributionRefusalAcrossTransports` | guard only in hub path |
| A10 | new code | `compose.image-drift` in types, OpenAPI, TS, boundaries, policy outcome, catalogue, en/de | registered everywhere | boundary allowlists | boundary + catalogue + producer-to-schema tests | remove from one allowlist |
| A11 | consumer reads shared result | drifted service's stale `local` result | omitted; `runningImageRefs` set | list + detail producers, web mapper | producer test via real list path; web mapper test | keep `updateInfo` |
| A14 | identity change | drift changed between confirmation and execution | refuse with fresh details | guard acceptance match | unit: accepted refs ≠ current | accept any listed service |
| A15 | external data | acceptance from a restricted user / > 32 entries | Full access; bounded | `access/decision.go`, binding | HTTP test | drop access check |
| A12 | new code | restore on drifted stack | allowed, existing checks enforced | `PrepareImageLifecycle` restore | unit | guard restore |
| A13 | external data | scheduled update on drifted stack | bounded policy outcome, no mutation | `policy_execution.go` | unit | — |
| B1 | external data | `pullPolicy: build` through binding, admission, normalise | accepted; other unknown values still refused | handler, `runtime_command.go` | HTTP admission test incl. invalid value | drop `build` from admission |
| B2 | external data | build service with own `pull_policy: never` | builds | `DecideDeployImageAction` | unit | inherited-only override |
| B3 | external data | non-build service absent / present under `build` | own policy or `missing` | coordinator | coordinator test asserting actual pull calls | pull always |
| B4 | external data | build request flags | `Pull = true` only under `build` | coordinator → `PrepareServiceBuildRequest` | coordinator test asserting the build request | leave Pull from compose |
| B5 | transport parity / identity | session contract < 31, stale target metadata ≥ 31 | refuse before transport, Direct and Edge | hub runtime sender | sender test with fake session, assert no send | check target metadata only |
| B6 | persisted transitional | build fails | run fails before any container change; baseline kept | coordinator | injected build failure in CI; real failing Dockerfile in C7 | recreate before build |
| B7 | new code | web `StackDeployOptions` | only `never`/`build` | `runtime-commands.ts` | web test incl. rejected value | allow any policy |
| B8 | persisted transitional | restore after Rebuild and deploy | returns pre-build image ID | lifecycle pins | sandbox C6 | — |

## Open product questions (kickoff)

Decided at kickoff (maintainer, 2026-12-08):
- K-1 Drift: warn and confirm, bound to the shown drift.
- K-2 Drift definition: only variable-based images whose running reference is
  neither the resolved one nor Docklet's last deployed one.
- K-3 Rebuild: base images pulled, cache kept, no toggle.
- K-4 An explicit rebuild overrides a build service's own `pull_policy`.
  Other services behave as in a normal deploy.
- K-5 Placement: stack detail dropdown, row menu, update dialog and M52
  advice.
- K-6 Approvals: milestone, pushes, draft closing PR, squash merge, record
  PR, sandbox and follow-ups. No release, no deploy, live hub read-only.

## Acceptance cells

Sandbox H (hub-local), D (Direct), E (Edge); the kit registry for pulled images.
Fixtures are created by the runner with `docker compose` outside Docklet.

- C1 **Drift shown** (H, E).
  - Setup: a stack with `image: ${X_IMAGE:-app-x:latest}` plus `build:`,
    started outside Docklet with `X_IMAGE=<kit registry>/app-x:v1` exported
    only to that invocation.
  - Expected: the row and dialog show "Runs a different image" with the
    service name, and no "built locally".
- C2 **Drift warning** (H, E).
  - On C1's stack, Deploy now, Redeploy and Rebuild and deploy each open the
    drift confirmation. Cancel sends nothing; container IDs, images and
    restore points are unchanged.
  - An API deploy without acceptance fails with `compose.image-drift`.
  - An update of a sibling service leaves the drifted container unchanged.
- C2b **Confirmed** (H). Deploy with definition images: the service runs the
  definition image. A changed drift between read and send refuses again.
- C3 **Remedy** (H).
  - A `.env` symlink beside the Compose file pointing to the outside env
    file: no drift, deploy allowed.
  - Separately: Shut down, then deploy: the container runs the definition
    image.
  - With stop mode "keep containers", Stop alone leaves the drift.
- C4 **No false positive** (H, D, E).
  - REG stacks show no drift.
  - A literal image edited in Docklet and deployed: no drift and no refusal.
  - A same-tag rebuilt stack: no drift.
- C5 **Rebuild and deploy** (H, E).
  - Setup: a build stack deployed by Docklet once (baseline present), with
    point readiness shown in the confirmation.
  - Change the build context, then run the action.
  - Expected: the image ID and container ID changed, and a restore point
    exists.
- C6 **Restore** after C5: back to the previous image ID (H).
- C7 **Build failure:** a broken Dockerfile makes the run fail with
  containers unchanged (H).
- C8 **Visibility** (H). Build-only, image-plus-build and no-build stacks:
  only the first two show the action. The update dialog shows the button
  instead of "built locally".
- REG: standard regression on H, D and E.
