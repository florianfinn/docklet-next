# Deploy run diagnostics

M54 (#770): deploy and redeploy runs explain themselves, and the stack detail
knows when containers are really gone. Steps in merge order: confirmed
container absence (#767), image outcome per service (#766), failed service and
health reason (#764), continuing a run without the final health wait (#765).

## Confirmed container absence in the runtime detail (#767)

The runtime detail (`GET /projects/{id}/runtime`, read by the assigned-user
stack page) lists every configured service. A service without a Compose `ps`
container used to be reported as `stopped` without `containerId`: the same
shape after `down`, for a never-deployed build-only service, and while an
external Compose name change has not been refreshed yet. The web therefore
could not tell removal from an unresolved lookup.

Decision: the producer reports the existing enum value `not-created` only for
confirmed absence. A configured service without a `ps` container is
`not-created` when the unscoped Compose container list succeeded and holds no
container of that service under the loaded Compose name, the stored observed
name, or the stack's working directory (the name the project list may still
attribute to the stack). Every other case keeps `stopped` (unresolved). When
the runtime lookup fails, definition services in the detail fallback are
reported `stopped`, never `not-created`.

`not-created` counts as stopped in the project status, so a fully removed stack
still reads `stopped` (rename gate, recovery persistence, detail status).

The web mapper projects `containersRemoved` from `not-created` alone, as the
project list already did; an unresolved `stopped` keeps the logs link, the
service restart and the header's shutdown offer. Rejected: inferring removal
from `stopped` without `containerId` in the mapper (misclassifies build-only
services and the name transition, PR #762); a new `containerState` field
(contract bump for the same result).

Compatibility: `not-created` is in the agent-hub enum since v11. Older agents
keep sending `stopped`, which the web treats as unresolved.

Scope limit: the admin stack page takes its service rows from the project list,
which reports `not-created` only for a stack without any container; partial
removal is visible on the assigned-user page only.

| Case | Decision | Test |
|---|---|---|
| `down` removed every container | all services `not-created`, status `stopped` | producer test on the serialized detail (real SDK `ps` against a label-filtering Docker fake) |
| build-only service never deployed | `not-created`, empty image | same |
| one service running, one removed | running row unchanged, removed row `not-created` | same |
| name changed, old name still runs the service | `stopped` | same; red without the stored-name check |
| name changed, stack directory runs the service under another name | `stopped` | same; red without the working-directory check |
| name changed, no container under either name | `not-created` | same |
| `ps` fails | definition fallback `stopped` | same; red without the fallback rewrite |
| absence list fails after `ps` | missing services `stopped` | same |
| assigned-user page on producer bytes | removed: no logs link, no shutdown offer; retained: link and offer stay | web test on `testdata/runtime-detail-absence.json` written by the producer test |

## Image outcome per service (#766)

Each row optionally carries `image` in the existing `deployServices` v1
metadata. `pulled` means a successful primary-image pull reported Docker's
"Downloaded newer image" trailer; `current` means its "Image is up to date"
trailer. Layer completion alone proves neither: Docker 29.8.2 can report a
newer image with no layer frames, or fail after "Download complete".

The call site scopes primary-image intent and commits the trailer only after
the pull returns successfully. Hook and image-volume preparation never records
an image outcome. Shared primary references credit every matching service.
`present` means preparation reused a local image (including an unexpired
refresh window); `never` means pull policy never; `sibling` means preparation
uses another service's build output; `build` means a successful local build,
including fallback after a failed registry pull. Outcomes stay bound to the
effective reference across model rebinding. For that reference, `pulled` survives
later checks, `current` survives `present`, and `build` and `sibling` supersede
pull results. `sibling` requires a build that ran during this preparation: a
redeploy pre-pull credits a shared tag to the builder and its consumers, a
rebuild means both run the local build output, and a builder that reuses the
pre-pulled image leaves both `pulled`.

Update and restore runs prepare under a forced `never` policy. Updates pull the
selected digest of each updated service bound to the pinned reference (#784).
An update always switches that service's image, so after a successful pin pull
its row reads `pulled` ("New image"), also when the target was already local and
Docker reported it up to date (maintainer decision); preparation of the file tag
afterwards cannot replace an outcome bound to another reference.
Restores skip the registry pull. The other rows of both kinds still show `never`
from the forced policy, because the update writes `pull_policy: never` into the
model itself; telling it apart from a file policy would need a lifecycle model
change, which is kept out as a documented limit. Unknown or absent trailers produce no
outcome.

The browser validates all six values; unknown values hide the projection.
A muted English/German reason appears on the row without changing the five
logical stage positions. Missing keys retain the previous presentation. The
optional nested key needs no OpenAPI change: the frozen v29 hub reads metadata
as `map[string]any`, and old browsers ignore unknown row keys. A line above the
rows counts the outcomes in the fixed order, reusing the row labels (#784);
with a truncated list it counts the shown rows.

| Case | Decision | Test / red mutation |
|---|---|---|
| daemon terminal frames without layer IDs or layers | parse before layer gate | captured 29.8.2 frames through ObservePull; remove trailer observation |
| failure or cancellation after partial frames or a trailer | no outcome committed | captured failed pull and termination tests; remove success guard |
| shared primary reference | credit both service rows | reporter intent test; remove row image emission |
| hook/volume reference also used by a service | no image credit from dependent preparation | preparation call-site test with an image-volume pull; pass primary for dependent images |
| pre-pull then local preparation | retain pulled over present and current over present | reporter precedence test; remove precedence guard |
| pre-pull of a shared tag, then a sibling rebuild or reuse | consumer sibling after a rebuild, pulled after reuse | pre-pull then preparation test (both paths); keep pulled over sibling / report sibling from configured tags |
| effective image identity changes | suppress the old reason | reporter rebind test; remove reference equality at emission |
| fallback build, never policy, sibling output | build / never / sibling | coordinator preparation test; replace each outcome with present |
| Direct and Edge, deploy and redeploy | key reaches hub read | real runtime relay test; drop row image emission |
| new values and old stored runs | validate six reasons, missing key unchanged | web parser test; drop image copy or validation |
| row rendering in English and German | muted translated reason | component test; remove reason element |

## Failed service and health reason (#764)

The coordinator observes the original Compose v5.6.0 Up error before wrapping
it, for deployments and service updates. Wrapped and joined wait errors resolve
container names against the configured model (exact custom names first, then
positive replica suffixes). Unknown or ambiguous names record nothing. Optional
`failure` in deployServices v1 is `unhealthy`, `exited` (with `exitCode`), or
`timeout`. A project-wide wait expiry marks only still-waiting health rows;
healthy, completed and never-waited rows retain their observations. Non-health
errors and run cancellation/deadline errors do not acquire a marker. Recovery
keeps its existing reporter suppression. Run status and coded Activity.error
remain unchanged. Direct and Edge relay the additive metadata unchanged.

Every reader sees the service and reason in the row and error box. Timeout reads
"Not healthy in time", never "Unhealthy"; a row with the optional `oneShot` key
(another service waits for it to complete) reads "Not completed in time" (#782).
A truncated row list (64 rows) lists failing services first; when failures alone
fill it, the error box adds that more services may have failed. No overflow count
is sent. Unknown failure/exit-code values hide
the entire projection; missing keys preserve old-producer rendering. Health keeps
its fifth logical segment, marked failed when a failure reason exists.

HTTP/demo admins additionally get the encoded stack Health link and the current
container's latest failing probe, read through useStack and useContainerHealth.
Probe output is live evidence, not a historical snapshot, and the line says it
is the current container's latest failed probe; nothing is persisted in the run.
URL userinfo, Authorization lines, bare Bearer/Basic tokens and values of
credential-named keys (token, password, secret, API/access key, auth; as
`key=value`, `key: value`, JSON key or CLI flag) are redacted before whitespace
collapse, best-effort, and the complete line is capped at 240 characters. Assigned users mount neither the stack read nor the probe read.
Missing containers/probes leave the reason and link available.

| Case | Decision | Test / red mutation |
|---|---|---|
| standard, custom and scaled container names | resolve only the failed service | real SDK Start wait through coordinator / remove ObserveUpFailure |
| exited container | preserve non-negative exit code | same Docker fake / omit exitCode emission |
| project wait expiry with healthy sibling | timeout only on waiting rows | same SDK wait / remove waiting-state guard |
| non-health, unknown name, custom precedence, wrapped/joined errors | no invented marker; exact names win | recognition tests / disable recognizer or exact-name pass |
| Direct and Edge | failure reaches hub read without classification change | real runtime wait / drop failure emission |
| invalid keys, old producer | fail closed, old rendering retained | parser tests / remove failure or exitCode validation |
| failed health segment and named reason | translated reason, stable positions | rendered row tests / remove failure override or reason |
| admin live diagnostics and assigned users | bounded redacted line, encoded link; no user probe read | error box tests / remove redaction, cap, encoding or admin guard |


## Continue without the final health wait (#765)

A running plain deploy or redeploy offers "Continue without waiting for health"
(hub-local, Direct and Edge). Updates, restores, recovery, observed updates,
service updates, the proxy resolver and self-update keep Compose's own wait:
only the runtime worker's deploy and redeploy branches attach a skip handle,
and `ComposeUp` without a handle is unchanged (`Up` with `Wait=true`).

Mechanism. With a handle, `ComposeUp` runs `Create`, lists the project
containers exactly as Compose's `start` does, runs `Start` with `Wait=false`
and then a port of Compose v5.6.0's project-wide final wait
(`compose_final_wait.go`): per-service goroutines, latched conditions, the same
error texts and events, pinned by tests against the SDK's own wait. `Start`
returning is the barrier: every `depends_on` wait has passed, so a skip can
never cut the dependency traversal short. A container that turns `unhealthy`
fails the wait at once, as in Compose, so a skip is possible while services are
still `starting`, not yet running, or not yet verified.

Decision. The wait has a small first-wins state machine. It opens only after
the baseline invalidation committed and the final wait finished its setup. A
skip request in that window, before the wait deadline and without a
cancellation, resolves it as skipped; a probe result that resolved first wins.
The final wait's own terminal probe result (the service error Compose's wait
returns, such as exited, `unhealthy` or a one-shot's non-zero exit) resolves
the decision as failed as soon as the error is formed, so a later skip is
refused; that first result is the error the wait returns, also when another
service fails later or reporting it outlasted the deadline;
the decision publishes no metadata on that path. A one-shot dependency whose
successful exit Compose confirmed during `Start` counts as verified from that
event, also while a sibling replica is still running.
Acceptance is in memory: an executor that dies before settlement leaves an
interrupted run, and the durable record is the successful settlement with its
warning. At acceptance the handle freezes three service lists — observed
`starting`, not running or not completed, not yet verified — and the deploy
rows follow the same decision: services in those lists read `skipped`, every
other waited service `done` (also when a late error event arrived before the
freeze), and later final-wait events are ignored. The row decision covers
every service; only the warning's name lists are capped.

Settlement. A skipped deploy settles `success` with the warning
`deploy.health-wait-skipped` (lists capped at 32 names each), written only in
the successful settlement; cancellation and later failures settle as before
without it. No baseline is captured: stack updates refuse with
`update.baseline-unavailable` until a verified configuration baseline is saved
again, and the previous restore point stays. Eligibility is published as
activity metadata `healthWait.skippable` and cleared on resolution and
settlement. Only state changes publish; refused requests write nothing, except
`finished`, which clears a control a probe failure left published.

Remote. Contract 30 adds the agent route and the Edge command
`runtime.skip_health_wait`. The hub sends the control only on a connection
whose admitted session reported contract 30 or later; otherwise it refuses
`unsupported-agent` without traffic. Typed refusals: `not-waiting`,
`finished`, `cancelled`, `already-requested`, `unsupported-run`,
`unsupported-agent`.
