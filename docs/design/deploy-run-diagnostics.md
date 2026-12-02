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
selected digests before that, outside the primary-image intent; restores skip
the registry pull. Updated rows therefore show no reason, and the other rows of
both kinds show `never` from the forced policy, not from the Compose file.
Crediting update pin pulls is a follow-up. Unknown or absent trailers produce no
outcome.

The browser validates all six values; unknown values hide the projection.
A muted English/German reason appears on the row without changing the five
logical stage positions. Missing keys retain the previous presentation. The
optional nested key needs no OpenAPI change: the frozen v29 hub reads metadata
as `map[string]any`, and old browsers ignore unknown row keys. There is no
run-level summary; that remains a follow-up.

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

Decided at kickoff: a health failure names the service for every run reader; a
project-wide wait timeout is shown as such, never as an unhealthy service;
admins get the Health tab link and the last health probe output (bounded,
redacted). Details follow with the step.

## Continue without the final health wait (#765)

Decided at kickoff: a running deploy or redeploy offers a control to continue
without waiting for health (hub-local, Direct and Edge; agent-hub contract
v30, older agents report the control as unavailable). The run then succeeds
with a warning naming the observed unhealthy services; the previous recorded
baseline and restore point stay and the new deployment gets no available
baseline. Updates, restores, recovery and the observed-update window keep their
health wait. The state machine gets its own design review before code.
