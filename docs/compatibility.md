<!--
Source: docklet-next/issues/363
Revision: b11b3e70e671dd3c862b966b1d279251842c7319
Retrieved: 2026-11-09
License: Apache-2.0
Deviations: Original release compatibility and supported-layout reference; agent contract 19 and module boundary (#472); agent contract 21 (#568); agent contract 22 (#586); agent contract 23 (#602); agent contract 24 (#626); agent contract 25 (#663); agent contract 26 (#681); agent contract 27 (#552); agent contract 28 (#735); agent contract 29 (#736); agent contract 30 (health-wait skip control, compact vulnerability list); agent contract 31 (image drift, Rebuild and deploy); agent contract 32 (image variable binding metadata, update strategy source); agent contract 33 (definition build hint on drifted services); agent contract 34 (update preparation progress, self-update layout code, minimum-age causes); agent contract 35 (confirmable warnings, honest unreadable reasons, env-write label edit); agent contract 36 (incomplete backup, copy key and redirect reasons).
-->

# Compatibility

Use the [installation package](install.md) for **linux/amd64**. No ARM image is
part of this release. The hub, agent, served API and UI share one product release
version; the UI uses the hub's version. Private JavaScript package metadata is
not the product version.

## Docker and Compose

Install Docker Engine and the Docker Compose plugin on each host. Generated agent
installers require Compose v2, a POSIX shell, `stat -c`, `awk`, `mktemp` and standard
file utilities (BusyBox is supported). Docklet negotiates the daemon API using its
ping response. The repository does not enforce a product-level minimum Docker
Engine or external Compose release number; API negotiation tests use simulated
API versions and do not prove complete Engine-version compatibility.

In-app updates use the embedded Compose implementation (`compose-go` v2.16.1 and
Docker Compose v5.6.0). These are library versions, not a requirement to install
that external Compose version. Updates require the supported layout described in
[upgrading](upgrade.md#when-the-action-is-unavailable).

## Agent and Edge boundaries

| Boundary | This release |
| --- | --- |
| Agent contract advertised by hub and agent (`AgentHubVersion`) | `36` |
| Minimum accepted agent contract (`MinimumAgentVersion`) | `18` |
| Edge protocol marker | `edge-protocol/1` |
| Minimum Edge marker value | `1` |

Contract numbers are wire-contract versions, not product SemVer. Agents with
contracts older than 18 cannot become compatible hosts; the hub reports
`update-required` and `agent.update-required`. Contracts 18 to 36 must also have
their expected schema fingerprints. Health/version reads and the agent update
recovery routes remain available with authentication. This is the first release
compatibility boundary for both Direct and Edge agents.

A contract-18 or contract-19 agent stays usable for all host functions except
optional modules and peer-stack confirmations. Modules need contract 20 with its
current fingerprint, because the proxy module requests changed in contract 20; on
an older host, or an Edge agent that does not advertise the module commands, the
module shows as unavailable for that host (`agent.update-required`) and receives
no module call.

Contract 20 adds the confirmation for runtime actions while another stack's
Compose name cannot be determined. Agents on contract 18 or 19 keep all ordinary
actions; such an action is refused there with "update the agent" and nothing
runs. Use **Update agent** to bring the host to the hub's version.

Contract 21 adds the reason code for a deploy without a restore point because
Docklet has not deployed the stack before. Agents on contract 18 to 20 keep
reporting the generic reason, and the hub shows the generic hint for them.

Contract 22 adds the read of a retained candidate scan run, which supplies the
final counts of a candidate scan. Agents on contract 18 to 21 keep scanning
candidates; the hub shows their candidate scans without counts.

Contract 23 adds the update eligibility read, which explains before any update
dialog why an image cannot be updated, and the agent's effective user and group
IDs in onboarding. Agents on contract 18 to 22 keep updating without a
pre-update eligibility explanation. Their onboarding reports still show
project-directory write access and can warn when it is unavailable; their
effective user and group IDs remain unknown. Proxy adoption, the container
update check and the per-host update check run on the hub.

Contract 24 adds the planned targets, target names and update flags of job runs,
the waiting witness of a deferred run, job activity counts and the
`update.image-not-pulled` reason. Agents on contract 18 to 23 keep running their
jobs; their own local job runs show no progress counts. Host and all-host update
checks run on the hub and show counts for every agent.

Contract 25 adds the proxy `metadata-loss` reason and its confirmation. A proxy
write whose replacement would lose extended attributes (for example a per-file
ACL) or other hard links is rejected with the list until the operator confirms;
inherited attributes pass. Agents on contract 18 to 24 keep every other module
request and still refuse targets with extended attributes
(`unsupported-metadata`); the hub answers a confirmation for them with
`agent.update-required`. Update agents together with the hub: a contract-25
agent behind an older hub is outside the supported upgrade order.

Each Edge peer advertises its own protocol marker. A missing, malformed or
duplicate marker counts as protocol 1. This release records the marker without
an Edge protocol refusal path; a future release raising the minimum must add
that enforcement. The agent contract check remains separate.

## Storage, hosting and limits

- SQLite is the only hub database. Database files require local persistent
  storage; network shares and FUSE, including network-backed named volumes, are
  unsupported. Earlier docklet-hub, Arcane, pre-release Docklet Next and
  development PostgreSQL databases or registrations are not imported.
- A dedicated domain or subdomain root is required. Sub-path hosting is
  unsupported for assets, routing, API, WebSockets, authentication and links.
- Official scratch images contain no shell or GPU utilities. The UI shows no GPU
  values with these images.
- In-app hub and agent updates have no automatic rollback. Recover manually using
  the saved env pin and a compatible database backup when needed. Agent updates
  cannot target a version newer than the hub. See [the upgrade guide](upgrade.md).
- Docklet is designed and tested for about 50 containers per host. The
  documented upper bound is 100 containers per host; Docklet does not enforce it,
  and hosts above it run outside the documented range.
- The Dashboard reads at most 500 events of the last 24 hours. When more exist it
  says so and links to the Activity Center, which keeps the full history.

## Minimum image age

The hub setting `updateMinimumAgeDays` accepts whole numbers from 0 to 90.
The default, 0, disables the age gate. Manual updates remain immediate. A positive
value delays scheduled updates until that many days after Docklet first committed
an observation of the selected platform manifest. This is observation age, not the
image creation date, and can delay security fixes too. Tag policies keep their
selected candidate; they do not choose an older tag to satisfy the age gate.

First observations survive hub restarts. Their key is the normalized repository,
platform and platform manifest. Entries unobserved for more than 120 days expire;
a later observation then starts a new waiting period. Changing the setting
recomputes eligibility on the next read and scheduled run.

Contract 26 adds the checked platform manifest and a service/manifest allowlist.
Eligible stack services can install while younger services wait. The executor
rechecks the allowlist against its resolved manifests before effects. Unknown
candidate age fails closed. Age-gated stack updates require contract 26 agents;
older agents are skipped before admission. Containers also need a check reply
with the platform manifest. The global minimum agent contract remains 18.
Migration 009 adds the observation column and the hub first-seen table on both
hub and agent databases; existing observations have no manifest until rechecked.
A hub upgrade alone does not give older agents the other executor fixes delivered
with this version. Upgrade agents to receive those fixes.

Contract 27 adds the reason `compose.env-attribution-unavailable`. The host that
runs a stack refuses a deploy, redeploy, service update or image lifecycle step,
before any change, when it cannot list the stack's containers to find the env
files the stack was started with. The extension is additive and the minimum agent
contract remains 18. An older agent never sends the reason: on its host such a
step still falls back to the stack's own inputs, so upgrade agents to get the
refusal on remote hosts.

Contract 29 adds optional rebuild advice to image update results: a local image
whose latest completed scan has fixable High, Critical or KEV-listed findings
carries a recommendation to rebuild it. It is never an update and offers no
update, pull or patch action. Agents up to contract 28 do not send it, so their
hosts show such images as plain "Local" until the agent is upgraded. The minimum
agent contract remains 18.

Contract 30 adds the final health-wait skip control for plain deploy/redeploy.
Only agents with a contract 30 verdict for the admitted connection receive it;
older agents return the typed `unsupported-agent` control refusal without traffic.
The global minimum remains 18 and ordinary reads stay compatible with v29.
Successful skips carry a warning and skipped health rows through Direct and Edge.
Acceptance is in memory until settlement; a crash before settlement interrupts
the run and the hub never replays a skip.

Contract 30 also adds a `compact` option to the full vulnerability list: rows omit
the advisory description and references, which the advisory detail still
returns. The security page requests it so that large finding lists stay below
the hub's response limit for agent replies. Agents up to contract 29 ignore the
option and send full rows; a host whose full list exceeds the limit keeps
showing "Scan data unavailable" until its agent is upgraded. The minimum agent
contract remains 18.

Contract 31 adds image drift and Rebuild and deploy. Image update results carry
the running image references of a service (`runningImageRefs`, with a
truncation flag), deploy options accept the `build` pull policy and an
`imageDriftAccepted` consent, and the stack compose read names its build
services. New codes are `compose.image-drift` and
`deploy.rebuild-unsupported-agent`. Before it sends a Rebuild and deploy
execution request to a remote agent, the hub checks that the admitted session
reports contract 31; an older agent is refused with
`deploy.rebuild-unsupported-agent` and never receives that request. Drift
detection and the drift guard run on the host that runs the stack, so a host
whose agent is on contract 30 shows no drift and does not guard its deploys
until the agent is upgraded. A contract-30 agent rejects a deploy request that
carries `imageDriftAccepted` with HTTP 400; the web sends that consent only
after a drift confirmation, which such a host never shows, and API callers must
omit it for such hosts. Contract 30 agents with their expected fingerprint stay
compatible, and the minimum agent contract remains 18.

Contract 32 adds optional image variable binding metadata to update eligibility
and refusals (`shape`, `targetValue`, `sharedWith` and the reasons
`variable-shape`, `variable-external` and `variable-shared`) and the effective
update strategy with its source. The stable version default, the automatic
version rule, the drift exemption rule and the opt-in `.env` rewrite run on the
host that runs the stack, so a host whose agent is on contract 31 keeps the
earlier digest default and refusal text until the agent is upgraded. Contract 31
agents omit the new fields and stay compatible; the minimum agent contract
remains 18.

Contract 33 adds the optional `definitionBuildHint` to a drifted service's
update information: the service has a `build:` section and its definition image
is missing on the host, so "Deploy with definition images" may build it from
source. The hint is produced on the host that runs the stack, so a host whose
agent is on contract 32 shows the drift confirmation without it until the agent
is upgraded. Contract 32 agents omit the field and stay compatible; the minimum
agent contract remains 18.

Contract 34 adds the preparation progress of a pending stack update (an optional
`preparationKey` in the runtime target request and the agent read
`GET /api/environments/0/runtime-target/progress/{key}`), the activity message code
`update.self-unsupported-layout` and the hub-only minimum-age reasons
`update.minimum-age-young`, `update.minimum-age-unknown` and
`update.minimum-age-agent`. Upgrade the hub first: a contract 33 agent gets no
preparation key, so the update dialog keeps its general checking text for that
host, and it stays compatible. A contract 34 agent behind a contract 33 hub is
refused by the hub's module gate until the hub is upgraded. The minimum agent
contract remains 18.

Contract 35 turns refusals on unreadable state into confirmable warnings (an
unreadable image drift check, a truncated drift list, container actions whose
Compose project no Docklet stack resolves, and an agent restart while the backup
state cannot be read), names unreadable files instead of reporting a change, and
adds the agent route for the direct env-write label switch. Upgrade the hub
first: the hub never sends a contract 34 agent a confirmation field, so such a
host keeps today's non-confirmable refusals and the editor draft for the
env-write switch, and it stays compatible. A contract 35 agent behind a contract
34 hub is refused by the hub's module gate until the hub is upgraded. The
minimum agent contract remains 18.

Contract 36 adds the reasons for incomplete backups, restores and volume copies, for a
missing copy key and for a host address that redirects.
Upgrade the hub first: a contract 35 agent stays compatible and keeps its
own backup engine and import rules until it is updated. A contract 36 agent behind a
contract 35 hub is refused by the hub's module gate until the hub is upgraded. The
minimum agent contract remains 18.
