# Warn instead of block (M64)

Decisions for milestone 64 (closing issue #885): #533 and #853. Rule: a refusal caused by a state Docklet
cannot read becomes a warning that names the reason and needs an explicit confirmation; a proven
obstacle stays a block. The #533 inventory (about 50 refusals) was decided per refusal at kickoff:

- confirmable: W1 drift check failed, W2 truncated drift list, W3 container of an unresolved Compose
  project (start/stop/restart), W4 host removal with unsettled runs, W5 agent restart with an unreadable
  backup state;
- block stays, reason becomes honest: E1 read failures reported as "changed" or "unsupported layout",
  E2 an unreadable stack `.env`;
- block stays unchanged: target stack model or env unreadable, update without a verified candidate,
  verified update without restore point or baseline (Redeploy stays the unguarded path), image delete
  or prune with unknown usage, volume or network delete when the inspect fails, ambiguous recreate
  journals, runs with an unknown outcome (Release exists), unknown container origin (assignment exists),
  self or agent update with unknown version, feed, digest or open runs, agent unreachable, startup
  recovery, undecryptable registry credentials, scheduled updates (no operator to confirm).

#853 adds a direct env-write switch on a revision-checked server-side label edit.

## Shared rules

- **Digest confirmation.** Every new confirmation uses the #531 model (`types/activity/runtime_peer.go`):
  the refusal carries a SHA-256 digest over a domain prefix and exactly the facts Docklet could not
  establish; the request echoes it; the executing host re-reads and accepts only an equal digest. A
  stale or missing digest repeats the refusal with a fresh digest. Digests never contain error text or
  host paths. W5 is the exception (plain acknowledgement), because the agent re-evaluates the only
  waived fact, unreadability, and a proven busy state still refuses.
- **Facts only.** Warning text states what Docklet could not read and what proceeding risks; it never
  guesses a cause.
- **Unattended actors never confirm.** Scheduled policies, updater batches and Auto Heal refuse as today.
- **No migration.** All new state is carried in requests, existing columns or memory.
- **Public data.** File details are stack-relative (or a basename for self-update); absolute paths
  stay in server logs.

## Steps and order

| Step | Item | Light | Owner | Done when |
|---|---|---|---|---|
| S0 contract 35 | foundation for S1–S6 | red | main thread | v35 fingerprint with v34 kept; OpenAPI, DTOs, EN/DE keys and classifications; mixed-version tests green |
| S1 drift confirmations | W1, W2 | red | main thread | BW1/BW2 rows red-proved; deploy, redeploy and update dialogs confirm on H, D, E |
| S2 unparented container actions | W3 | red | main thread | B3 rows; confirm flow on H, D, E |
| S3 removal releases unsettled runs | W4 | red | worker A after S0 | B4 rows; dialog lists and releases runs |
| S4 restart with unreadable backup state | W5 | red | worker A after S3 | B5 rows |
| S5 honest unreadable reasons | E1, E2 | red | worker B after S0 | BE1/BE2 rows |
| S6 direct env-write switch | #853 | red | main thread (Go writer), worker B (web) | B6 rows |

Red for all steps: contract, admission, agent surface or simple-user authorisation. Owned paths: S1
`internal/project/{image_drift,lifecycle_deploy,lifecycle_preflight,lifecycle_workflow,lifecycle_recovery}.go`,
`internal/activity/{runtime_command,runtime_sender,runtime_executor,runtime_image_boundary}.go`, the drift
web surfaces; S2 `internal/activity/runtime_{http_service,admission,executor,receiver,peer,peer_store}.go`,
`internal/project/runtime_identity.go`, runtime peer web surfaces; S3 `internal/activity/runtime_{environment,recovery}.go`,
`internal/environment/{service,handler_registration}.go`, host removal web; S4
`internal/system/agent_restart.go`, `internal/environment/{handler_restart,restart_controller,restart_transport}.go`,
`environment/children/proxy/restart.go`, restart web; S5 `internal/project/lifecycle_external.go`,
`internal/selfupdate/{compose,helper,eligibility}.go`, `internal/project/children/update/service.go`,
`internal/project/{handler,handler_workspace,service_workspace}.go`, `internal/activity/runtime_remote_apply.go`;
S6 `internal/project/lifecycle_env_label.go` (new), `access/{routes,rules}.go`,
`activity/capabilities_users.go`, `pkg/libarcane/edge/commands.go`, env-write web surfaces.
`runtime_sender.go` is shared by S1, S2 and S5: the main thread merges it.

## S0 Contract 35

`AgentHubVersion` 34 → 35, fixture `agent-hub-v35.json`. The released v34 fingerprint stays accepted
explicitly by `AgentCompatible` and `ModuleCompatible` (pattern of v33 in M63). `docs/compatibility.md`:
hub first. A v34 agent decodes runtime bodies with `RejectUnknownMembers`, so a new field would fail
closed with an unclear error; the hub therefore never sends a new field to a peer below 35 and answers
`agent.update-required` instead (pattern of `acknowledgedUncertainty` below 20, `runtime_sender.go:104`).
New agent producers emit new codes only when the request carries `X-Docklet-Hub-Contract ≥ 35`.
Field-bearing senders, each with a v34-peer test: `RuntimeSender.Execute` and `Resolve` (W1, W2, W3),
the agent restart transport (W5), and the web gates for #853 (the hub forwards the new route only to
agents ≥ 35; for older agents the web keeps the draft flow). W4 never reaches an agent.

- W1/W2: `DeployOptions.driftUnavailableAccepted` and `LifecycleRequest.driftUnavailableAccepted`
  (optional, `^[a-f0-9]{64}$`); `ImageDriftAcceptance.runningImageRefsDigest` (optional, same pattern);
  code `compose.drift-unavailable`; project detail `Details.driftUnavailable {reason, file?, digest}` and
  `ServiceUpdateInfo.runningImageRefsDigest`. New fields join canonical intent options only when
  non-empty, so retained v34 commands keep their digest.
- W3: `Problem.parent` (`RuntimeParentWarning {project, reason, digest, count, peers≤16}`, reason
  `compose.project-external | compose.owner-unreadable`), `RuntimeTargetMetadata.unparented {project, reason}`,
  message code `runtime.parent-acknowledged`. The request reuses `acknowledgedUncertainty`.
- W4 (hub only, not fingerprinted): optional body `{releaseRuns: {runIds ≤ 64, acknowledged: true}}` on
  `DELETE /environments/{id}`; 409 problem `EnvironmentRemovalBlocked {code, runs[{runId, type, target, state, releasable}]}`,
  code `environment.runs-unsettled | run.busy`, state `outcome-unknown | running | dispatching`.
- W5: `host.backup-state-unknown` in `HostProblem` and `AgentRestartRun.code`; optional body
  `{acknowledgeBackupStateUnknown: bool}` on the hub and agent restart routes; the restart transport
  sends `X-Docklet-Hub-Contract`.
- E1/E2: `Problem.unreadable {kind, file?}` for `update.snapshot-unavailable`; `update.self-file-unreadable`
  (self-update operation, eligibility, fleet target, activity message); `project.env-unreadable` (project
  problem and run terminal code).
- #853: agent route `PUT /environments/{id}/projects/{projectId}/env-write` (`set-project-env-write`) in
  the route snapshot and the Edge allowlist (`project.env_write`); codes `compose.revision-conflict`,
  `compose.label-edit-unsupported`; optional `UpdateEligibility.savedRevision`.

Every new enum member gets EN and DE keys and a wire-code classification in the same commit.

## S1 Drift confirmations (W1, W2)

### W1 decision
`imageDrift` failures other than cancellation return `compose.drift-unavailable` (503 as today, so
scheduler retry classification stays unchanged) with a reason category: `compose-file` (read or parse
of the primary file), `baseline`, `containers` (client, list, inspect). Inventory projects the same
observation as `Details.driftUnavailable`. Digest: `SHA-256("drift-unavailable/v1\n" + lifecycle
identity + "\n" + reason + "\n" + file)`. At admission and again at execution:

- the re-read succeeds → normal drift rules; the echoed digest waives nothing;
- the re-read fails with the same digest → proceed without the drift check; the confirmation is part
  of the run's intent digest and the executing host logs the skipped check with its reason;
- otherwise → `compose.drift-unavailable` with the fresh reason; the dialog reopens.

The recorded `--env-file` attribution (`compose.env-attribution-unavailable`) runs first and stays a hard
block that no digest waives. Confirmable surfaces: stack deploy, start, redeploy, rebuild (including bulk
deploy, where a cancel counts as skipped) and the interactive stack update dialog. Container redeploy of
a Compose service, updater batches and scheduled policies refuse with the code (their drift refusal is
unconfirmable today too). The code joins the pre-effect lists at `runtime_executor.go:143`,
`lifecycle_recovery.go:41` and `runtime_image_boundary.go:83`, or the dialog would never open.

### W2 decision
`serviceImageDrift` keeps a digest of the full sorted, distinct running-reference set, computed before
the display cut, projected as `runningImageRefsDigest`. An acceptance with a digest matches when it
equals the full-set digest; one without keeps today's rule. Truncated rows are confirmable when the
digest is present and stay remedy-only otherwise (v34 agent detail).

### Break map
| # | Row kind | Case | Decision | Test | Red mutation |
|---|---|---|---|---|---|
| BW1.1 | new code | each reason (compose file read, compose parse, baseline decode, client, list, inspect), each asserted against its producer branch | `compose.drift-unavailable` + reason | table test over injected failures | map a branch back to env-attribution |
| BW1.2 | separation | recorded `--env-file` listing fails, digest echoed | env-attribution, no waiver | one test per caller (deploy point, lifecycle preflight, lifecycle workflow, service update, service image update) | check drift consent before attribution |
| BW1.3 | identity | reason or target identity changes after the read | refused, fresh digest | admission test | compare reason only |
| BW1.4 | partial state | digest echoed, re-read succeeds with real drift | `compose.image-drift` unless rows accepted | admission test | treat consent as drift waiver |
| BW1.5 | transitional | observation recovers between admission and execution | normal drift rules at execution | workflow test | skip the execution re-check |
| BW1.6 | unattended | policy, updater batch, container redeploy, Auto Heal (or proof it never reaches `imageDrift`) | refused with the code | scheduler + container tests | accept consent from the system actor |
| BW1.7 | intent | with and without consent; v34-shaped command | different digests; v34 digest unchanged | `runtime_command` golden test | always append the field |
| BW1.8 | parity | Direct, Edge, v34 agent | forwarded on ≥ 35; `agent.update-required` below | real Direct HTTP + Edge tunnel; gate test | send the field to v34 |
| BW1.9 | recording | refusal after point creation | run carries the code; dialog opens | executor test + controller DOM test | drop the code from a pre-effect list |
| BW1.10 | consumer | producer detail into controller, bulk and update dialog | confirm sends the digest; cancel skips | web tests from producer fixtures | send without digest |
| BW1.11 | public data | file outside the stack root, error text with a host path | file stack-relative or absent | projection test | copy `err.Error()` |
| BW2.1 | external entry | 6 references incl. duplicates and shuffled order, digest echoed | admitted | `requireDriftRows` test | hash the displayed 4 |
| BW2.2 | identity | a 7th reference appears after the read | `compose.image-drift` | admission test | ignore changes past 4 |
| BW2.3 | legacy | truncated row without digest | refused | unit test | drop `!row.Truncated` |
| BW2.4 | consumer | truncated row with and without digest | confirm vs remedy-only | DOM test | confirm without digest |

## S2 Unparented container actions (W3)

### Decision
`start-container`, `stop-container` and `restart-container` on a container with a
`com.docker.compose.project` label that no Docklet stack resolves answer `runtime.parent-unresolved`
with a confirmable `parent` warning; confirming re-admits with its digest. Recreate, redeploy, update,
image restore and Auto Heal stay hard; kill, pause and unpause never pass runtime admission and stay
unchanged. A `compose.duplicate` owner and an empty label stay hard. This revises
`runtime-control.md` (unparented scope) and `stack-env-and-peers.md` AUTO-2; both are updated in S2.

- Reason: `compose.owner-unreadable` when at least one stack row is unreadable, else
  `compose.project-external`.
- Digest: `SHA-256("parent-unresolved\0" + containerID + "\0" + label + "\0" + sorted "peerId:reason\n")`
  over all unreadable rows; the domain prefix never equals a #531 digest. It is canonicalised into the
  options, so idempotency key, gate key and `acknowledged_uncertainty` bind it.
- One predicate `runtimeParentWaived(op, resolved)` at every check site (http service, admission,
  executor, receiver).
- Pre-effect recheck: a parent that now resolves yields `runtime.target-changed` with zero effects.
- Audit: one `runtime.parent-acknowledged` message `{project, reason, count, peers≤16}` in the admission
  transaction.

### Scope lock
The gate scope stays `container:<id>`. An acknowledged unparented admission is additionally refused
with `run.busy` while a stack run whose target name equals the label is active on the same
registration (query only, no new column). The reverse direction is a documented limit: a stack run
admitted while an acknowledged container start/stop/restart is active is not blocked, because the owner
was unknown when the container run was admitted; the dialog says "Docklet locks only this container".

### Parity and old agents
The agent sends `parent` and `unparented` only for requests with hub contract ≥ 35, otherwise today's
problem. The hub offers the confirmation only for peers ≥ 35; for a v34 peer the refusal stays
non-confirmable with the existing update-required text. The hub admits only when the agent's metadata
echoes `unparented`; the receiver re-checks the digest.

### Web
`runtime-commands.ts` retries once after `runtime.parent-unresolved` with `parent` through the
generalised `confirmRuntimePeers` (`{kind: "peers" | "parent"}`); the dormant `RuntimePeerDialog` gets the
parent variant. Bulk start/stop skips unparented containers and lists them as refused. The confirmation
is per action.

### Break map
| # | Row kind | Case | Decision | Test (real transport?) | Red mutation |
|---|---|---|---|---|---|
| B3.1 | new code | external, owner unreadable, duplicate, empty label | reason per rule; duplicate and empty stay hard | resolver table test | classify duplicate as unreadable |
| B3.2 | identity | digest of another container, label or peer set | refusal with fresh warning | admission test | drop containerID from the digest |
| B3.3 | operation set | recreate, update, restore with a valid digest | still refused | http service + receiver tests | waive for all container operations |
| B3.4 | identity change | owner becomes readable between admission and execution | `target-changed`, zero effects | executor test | skip the parent comparison when waived |
| B3.5 | persisted state | active stack run named like the label | acknowledged container admission `run.busy` | conflict test | omit the stack-name predicate |
| B3.6 | retained key | same key, different digest | `run.request-mismatch` | ownership test | exclude the digest from options |
| B3.7 | parity | Direct and Edge confirm path | agent echoes `unparented`, executes | Direct HTTP + Edge tunnel (yes) | hub admits without echo |
| B3.8 | mixed versions | hub 35 / agent 34; agent 35 / hub 34 | non-confirmable; legacy problem | header-gated Direct tests (yes) | send `parent` without the header |
| B3.9 | audit | confirmed run, retried | one message | store test | write on retry too |
| B3.11 | stale confirmation | unreadable rows change or clear between warning and confirm | fresh refusal, or normal admission when the parent now resolves | admission test | accept the old digest |
| B3.10 | consumer | 409 with `parent` → dialog → re-admission | one re-admission; cancel sends nothing | DOM test from producer fixture | re-admit without digest |

## S3 Removal releases unsettled runs (W4)

### Classification of unsettled receipts
- `outcome-unknown` (releasable): exactly the `Release` predicate (`runtime_recovery.go`).
- `running`: `executor_state IN ('accepted','executing')` and the executor answers the existing
  reconcile query within 5 s during this request. No answer → transport unknown → releasable.
- `dispatching`: `dispatch_state = 'pending'` → block (it resolves within the dispatch budget).
- Recreate journals of remote runs live on the agent; the hub journal check covers only the local
  environment, which cannot be removed. Unchanged.

### Flow
`DELETE` without body and unsettled rows → refresh → 409 `environment.runs-unsettled` (all releasable)
or `run.busy` (any running or dispatching), each listing every row. `DELETE` with
`releaseRuns {runIds, acknowledged: true}`: mark the runs recovering and await their dispatch and query
tasks (factored out of `Release`); then one transaction re-reads the unsettled set, requires it to equal
`runIds` with every row still releasable, writes the `released` disposition per run (actor, fixed reason
`environment-removal`, acknowledged) and runs the existing removal body. Any failure rolls everything
back. Messages and activity publish after commit. Global admin only. Web: the host card removal dialog
lists the runs with a release-and-remove action; on `run.busy` it lists them with open-run links and no
confirm.

### Break map
| # | Row kind | Case | Decision | Test (real transport?) | Red mutation |
|---|---|---|---|---|---|
| B4.1 | classification | unknown/transport, unknown/continuity, sent, accepted, executing, dispatch pending | releasable ×3, running ×2, dispatching | table test | reuse `heldReceiptsInternal` |
| B4.2 | reachability | executing row, agent unreachable / answers executing | releasable / running | fake transport + Direct HTTP stub (yes) | skip the refresh |
| B4.3 | late change | new run or new evidence between preview and confirm | 409 fresh list, nothing released | transaction test | accept a subset |
| B4.4 | atomicity | removal body fails after at least one removal-side write | nothing released, host kept | injected error | release in a separate transaction |
| B4.5 | concurrency | dispatch or query task in flight | cancelled and awaited first | `-race` test | skip the recovering marks |
| B4.6 | audit | confirmed removal | each run released with actor and reason; publish after commit | store + publish test | publish inside the transaction |
| B4.7 | consumer | 409 → dialog → confirm body | exact runIds; no confirm on `run.busy` | DOM test from producer fixture | confirm offered on `run.busy` |

## S4 Restart with unreadable backup state (W5)

An agent ≥ 35 that receives hub contract ≥ 35 answers a failed busy read without proven busy with
`host.backup-state-unknown`; `acknowledgeBackupStateUnknown: true` lets the restart proceed. Proven busy
is always `host.busy`. `agentWork` returns `(false, err)` instead of `(true, err)` for a non-problem read
error. The hub's unsettled-receipts check stays hard. The settled run carries the new code, which joins
the `refused` set (late-proof rule as for `host.busy`). "Restart anyway" creates a new run whose
acknowledgement lives in memory only: after a hub restart before the send, the request goes out without
it and the agent refuses again (safe side, no migration). The body is sent only to agents ≥ 35. An agent
35 without the header answers `host.busy`.

| # | Row kind | Case | Decision | Test (real transport?) | Red mutation |
|---|---|---|---|---|---|
| B5.1 | new code | busy+err; err only; self-update busy problem | host.busy; backup-state-unknown; host.busy | agent table test | keep `busy \|\| err` |
| B5.2 | acknowledgement | ack + unreadable; ack + proven busy | accepted; host.busy | agent handler test | ack bypasses busy |
| B5.3 | parity | Direct and Edge carry body and header | agent sees both | Direct + Edge tunnel tests (yes) | drop the body on Edge |
| B5.4 | mixed versions | agent 35 without header; hub 35 → agent 34 | host.busy; no body | transport tests (yes) | emit the code without header |
| B5.5 | restart | hub restarts before the acknowledged send | sent without ack, refused again | controller recovery test | persist or replay the ack |
| B5.6 | late proof | refusal after the deadline | handled like host.busy | deadline test | omit the code from `refused` |
| B5.7 | consumer | run with the code → dialog → second POST | one POST per confirm; none for host.busy | DOM test | offer retry for host.busy |

## S5 Honest unreadable reasons (E1, E2)

### E1
Lifecycle reuses `update.snapshot-unavailable` (same files, same meaning, already a block) with
`unreadable {kind: projects-directory | beside-stack | recorded-input, file?}`. In
`checkLifecycleExternal` a projects-directory error, an outside-input read error and a
`FreshComposeInputs` permission or IO error return it; a hash mismatch, a missing recorded input and an
input now outside the stack stay `update.target-changed`. `lifecycle_preflight.go` passes the code through
instead of `update.config-drift`. `RuntimeSender.metadata` allowlists the detail for that code only.
Self-update gets `update.self-file-unreadable` (basename only): Lstat errors other than not-exist, dotenv
`*fs.PathError` and the compose read error map to it; missing, symlink, non-regular and loader errors
stay layout. It is not remembered for eligibility, so a fixed permission is eligible again.

### E2
`ErrProjectEnvUnreadable` becomes the typed problem `project.env-unreadable` (400) with
`{file: ".env", uid, gid}` on editor save, workspace apply, legacy down and runtime down; the error text no
longer carries the host path. `runtime_remote_apply.go` accepts it as a failed-run terminal code from
agents ≥ 35. Text: "Docklet (uid {uid}, gid {gid}) cannot read .env in this stack. Fix its permissions or
set PUID/PGID." (EN, DE).

| # | Row kind | Case | Decision | Test | Red mutation |
|---|---|---|---|---|---|
| BE1.1 | external entry | beside-stack file mode 000 | snapshot-unavailable + file | lifecycle test | keep target-changed |
| BE1.2 | no false honesty | bytes changed; recorded env file missing | target-changed | lifecycle tests | map every error to unreadable |
| BE1.3 | preflight | baseline check hits an unreadable file | snapshot-unavailable | preflight test | `!= nil → config-drift` |
| BE1.4 | transport | detail through Direct/Edge; host path injected | safe file kept, unsafe dropped | sender test | forward unchecked |
| BE1.5 | self-update | env EACCES; compose read EACCES; symlink | unreadable, unreadable, layout | `compose_test` table | collapse to layout |
| BE1.6 | persisted state | refusal remembered, permission fixed | eligible again | eligibility test | remember every pre-effect code |
| BE1.7 | remote | agent operation with the new code | fleet target and activity keep it | settlement test | replace with self-failed |
| BE2.1 | new code | save with `.env` mode 000 | 400 `project.env-unreadable` | handler test | generic 400 |
| BE2.2 | public data | every producer and wrapper (huma error body, run error text, activity message, workspace problem) | no absolute path in body, run error or activity | temp-dir prefix assertion | include the path |
| BE2.3 | parity | down on Direct/Edge; v34 agent | coded failure on ≥ 35; `runtime.failed` on v34 | remote apply test | reject the code |
| BE2.4 | consumer | editor save and down run | EN/DE text | web tests | unmapped code |

## S6 Direct env-write switch (#853)

### Decision
`PUT /environments/{id}/projects/{projectId}/env-write` with `{services[], enabled, expectedRevision}`.
The host holding the project edits the primary Compose file under `contentMu` and applies all services
or none (the switch row covers every service coupled through one variable). Replies: 204, 409
`compose.revision-conflict`, 422 `compose.label-edit-unsupported`. Rejected: a revision on the generic
Compose save (the client would still build the bytes and every editor save would change), a per-service
route (a shared variable could half-save), a server dry-run route (extra surface for a prediction the
write makes anyway).

- Revision: `lifecycleInputs(p).SavedRevision`, the fence of `lifecycleWrite` and the pin write, compared
  inside `contentMu` just before the write. The client takes it from the new optional
  `UpdateEligibility.savedRevision`, computed from the same snapshot as the rows on screen.
- Edit: port `editEnvWriteLabel` to Go over yaml.v3 node positions with a byte splice, never re-encoding,
  with every refusal of the TS version plus `lifecyclePrimaryDocument`'s. Verify before writing: the
  re-decoded node tree differs only in the label entry (and the `labels:` key when added or removed),
  and the reloaded compose-go model differs only in that label. Bytes outside the spliced lines stay
  identical (BOM, comments, CRLF, trailing newline); in-place write keeps the mode; caches invalidated;
  project event `env_write_label`. Desired state already present → 204 without a write.
- Authorisation on the server: route and rule entries (`Level: Full`, `ProjectPath`),
  `authz.PermProjectsUpdate`, capability `setEnvWrite`; the web only reads the descriptor.
- Web: a mutation sends `savedRevision` and invalidates `["stack", id]` on settle. It replaces the draft
  flow when the host is local or the agent is ≥ 35, `setEnvWrite` is available and eligibility carries a
  revision; otherwise the draft flow stays. 409 shows a new `envWriteSaveConflict` text in the row's
  conflict slot; 422 shows the copyable snippet. The TS splice stays as the pre-decision (no request when
  it refuses); the server's 422 wins when they disagree. The switch is disabled while the page's editor
  draft is dirty, with that reason, because the editor save has no revision check.

### Break map
| # | Row kind | Case | Expected | Test | Red mutation |
|---|---|---|---|---|---|
| B6.1 | concurrent write | editor save between eligibility read and switch | 409, file = editor bytes | interleaved service test | compare outside `contentMu` |
| B6.2 | concurrent run | switch during `lifecycleWrite` | serialised; second writer refuses | `-race` test | drop the lock |
| B6.3 | map form | add, change, remove one of several | one line differs | golden byte test | re-encode the tree |
| B6.4 | list form | add, replace, remove `- key=value` | one line differs | golden byte test | treat a list as a map |
| B6.5 | last label | remove the only label | `labels:` line gone, neighbours identical | golden test | remove only the pair |
| B6.6 | bytes | CRLF, BOM, comments, no trailing newline, 4-space indent | only spliced lines change | golden fixtures | always write `\n` |
| B6.7 | unsupported | each refusal form and an override file | 422, file unchanged | table test | delete one refusal |
| B6.8 | verify | edit with an extra model change | 422, no write | fault injection | skip the compare |
| B6.9 | parity | shared corpus `types/updater/testdata/env-write-label/` | Go and TS agree on verdict and bytes | Go test + vitest | change one side |
| B6.10 | group | second service unsupported | 422, neither changed | service test | per-service write loop |
| B6.11 | transport | Direct and Edge through the real proxy | agent file changed, codes pass | httptest + tunnel (yes) | drop the allowlist entry |
| B6.12 | old agent | agent 34 | draft flow, no PUT | web test | gate on ≥ 23 |
| B6.13 | simple user | Full / Restricted / unassigned stack | 204 / 403 / 403, proxied too | access + middleware test | `Level: Restricted` |
| B6.14 | consumer | 204 / 409 / 422 through the real decoder | refetch; conflict text; snippet | DOM tests | map 409 to the snippet |
| B6.15 | idempotent | desired state present | 204, no write | service test | always write |
| B6.16 | surface parity | route snapshot, Edge allowlist, capability descriptor | all three list the route; the web shows the switch only when the descriptor allows it | snapshot + allowlist + capability tests | drop one entry |

## Acceptance matrix

Sandbox H (hub-local), D (Direct agent), E (Edge agent) with the kit; standard regression REG via
`reg.mjs` on H, D, E. Multi-host cells only where behaviour crosses the remote path.

| Cell | Behaviour | Hosts | Runner observes |
|---|---|---|---|
| A1 | W1: a stack with an interpolated image (`image: app:${TAG}`) whose stored baseline payload is corrupted in the host database (the drift check fails with reason `baseline`; the deploy needs no baseline): redeploy shows the reason, confirm runs it | H, D, E | dialog, run output |
| A2 | W2: a service with more than four distinct running references confirms and redeploys | H, D | dialog, run |
| A3 | W3: `docker compose -p ext up` container: start/stop/restart warn (external) and run after confirm; recreate refused | H, D, E | dialog, run, audit message |
| A4 | W3: a second registered stack whose compose file is mode 000, plus an external `docker compose -p ext` container: the warning names that stack as possibly owning the project | H | dialog |
| A5 | W4: a host whose agent was stopped mid-run lists the run; one confirm releases and removes it; the run shows released | D, E | dialog, activity, host list |
| A6 | W4: a reachable host with an executing run blocks removal with "running" | D | dialog |
| A7 | W5: a backup of a large volume (about 500 MB of random data) is running: the restart is refused with no restart-anyway | D, E | dialog, agent instance unchanged |
| A8 | E1/E2: a beside-stack file and the stack `.env` at mode 000 name the file in update and save/down; no host path in responses | H, D | dialog, editor, run, response body |
| A9 | #853: the switch on and off for a map-form and a list-form stack changes only the label lines; eligibility refreshes | H, D, E | file diff, eligibility row |
| A10 | #853: an editor save in a second tab, then the switch: conflict text, file unchanged by the switch | H | row text, file bytes |
| REG | standard regression | H, D, E | kit |

Cell setup notes: A1 edits the baseline row with the kit's database access and restores the ownership of
the hub database afterwards (65532:65532); the recorded `--env-file` hard block stays covered by BW1.2 in
CI. A8 needs the hub or agent process to run as a user that cannot read mode 000 files (default image
user, not root).

Exclusion rule: a cell may be excluded only for a named environment limit with the runner's check that
the limit holds, or with baseline evidence that the same behaviour fails on the previous main package;
regressions and required milestone behaviour always count. Proposed: X1 W5 unreadable backup state has no
production trigger in the sandbox; B5.1–B5.3 carry it in CI; no cell. Request budget advisory; delta runs
by sub-part; exact main as a delta run.
