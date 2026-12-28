<!--
Source: docklet-next/issues/363
Revision: b11b3e70e671dd3c862b966b1d279251842c7319
Retrieved: 2026-11-09
License: Apache-2.0
Deviations: Original upgrade and manual recovery instructions verified against self-update and database producers.
-->

# Upgrade Docklet Next

Create and download a hub archive from **Hub database** › Hub database backups
(`/hub-backups`) before
upgrading. Keep the external encryption key and the current Compose/env files
with protected recovery material. Hub archives contain the two SQLite databases;
they do not contain workload volumes, project files or external secrets.
Check [compatibility](compatibility.md) and the target release notes first.

Migrations run forward at startup. An older binary may refuse a database migrated
by a newer release. Earlier docklet-hub, Arcane, pre-release Docklet Next and
development PostgreSQL databases or registrations cannot be imported; those
installations need a fresh baseline as described in [installation](install.md).

## Update from the application

As an administrator, open **Hub settings › Updates** (`/settings/updates`). Select **Update Docklet**
for the hub or **Update agent** for a host. Review the target and confirm. The
hub's confirmation links to Hub backups. Follow the run in the activity view;
the browser reconnects and reloads after a confirmed successful hub update.
Update the hub first: an agent target cannot be newer than the running hub.

The updating process pulls the target by digest and starts a short-lived helper
container from the new image. The helper backs up the project's env file, writes
`HUB_IMAGE` or `DOCKLET_AGENT_IMAGE` with the new pin, and uses the embedded
Compose implementation to bring up **that one service**, without recreating its
dependencies or removing orphans. Later manual Compose commands keep the new pin.
The helper checks the replacement's health for up to 120 seconds.

The helper runs as root. It preserves the original env owner and mode on its
own env replacement and backup, and gives its result file to the application's
UID/GID with mode `0640`. It changes ownership only on files it creates itself.
It does not migrate or open the database; normal application startup does that.

There is **no automatic rollback** for hub or agent updates. A failure before
any container mutation may restore the original env bytes. Once the container
swap can have started, a health failure or unknown outcome requires manual
recovery. Read the run result and inspect the actual running service before
retrying.

New agents still start at the installation package's agent version, even after
an in-app hub update. Use **Update agent** afterwards to bring them up to the hub.

### When the action is unavailable

The page shows a state, a refusal reason and manual commands when the live
check can return them. In-app updates require an official stable image in a
replayable Compose installation. The main reasons are:

| Code | Meaning and next action |
| --- | --- |
| `update.self-not-compose` | Required Compose project, service or file labels are missing. Use the installation's manual method. |
| `update.self-custom-image` | The current repository or tag is not the official stable release matching the binary version. Update the custom image manually. Prerelease and development images are also ineligible. |
| `update.self-unsupported-layout` | The recorded Compose layout or mounts cannot be replayed. Follow the [manual upgrade steps](#upgrade-manually) using the recorded inputs. |
| `update.requires-hub-update` | The proposed agent version exceeds the hub; update the hub first. |
| `host.busy` | Another host operation is active; let it finish. |
| `feature-disabled` | Release checks are disabled by `UPDATE_CHECK_DISABLED`. |
| `update.check-unavailable` | Release, image or installation information could not be checked. Restore access and check again, or use the manual path. |
| `update.system-version-unknown` | The running build has no usable product version. Use a versioned image manually. |
| `update.self-failed` | The update failed. Keep the previous configuration and recover manually; see [Recover a failed in-app update](#recover-a-failed-in-app-update). |
| `update.outcome-unknown` | The outcome could not be confirmed. Inspect the running service before trying again; see [Recover a failed in-app update](#recover-a-failed-in-app-update). |

The supported layout has a Compose working directory and ordered config files
recorded in container labels, and one interpolation env file inside that directory
(the recorded file or its `.env`). The files must be regular and free of symlink
components; `include` and `extends` are refused. Required interpolation inputs
must resolve from that env file. The effective image must match the running
container and change when the role's image variable changes. Selected service
env/label files must also stay inside the directory. The helper needs a
bind-mounted Unix Docker socket and writable mounted application data; TCP/TLS
daemon endpoints and socket proxies do not meet this profile. Full file/layout
validation runs in the helper before the env pin is changed, so a later
validation failure can still occur after the button was enabled.

For example, a Compose service with a literal hub image cannot be updated in
the app. Use `image: ${HUB_IMAGE:-<current hub image reference>}` in its place,
with the repository and version of your running hub as the fallback. Agent
services use `DOCKLET_AGENT_IMAGE` in place of `HUB_IMAGE`.

When the helper refuses this layout before any change, the run and update
view report `update.self-unsupported-layout`. Hub settings also replace the
update button with manual instructions for that container. After correcting
the file, recreate the hub container with Compose for the live check to
evaluate the installation again. If only the image line changed and `.env`
still names the same reference, Compose sees no change; recreate explicitly with
`docker compose up -d --force-recreate --no-deps hub`. Both the running hub and the target helper
need to support the specific refusal code. Older pairs report
`update.self-failed`.

## Upgrade manually

For the hub, download the target release package and [verify its checksums](install.md#download-and-verify-the-package).
Keep the existing project name, persistent volumes and private settings. Compare
the target Compose file with your local one and apply required changes. Copy
the target hub and agent image references from the verified package or manifest
into `HUB_IMAGE` and `DOCKLET_AGENT_IMAGE` in your existing `.env`. Setting both
keeps newly generated agent files on the target package version.

From the original installation directory, using the same project and file
inputs as installation, run:

```sh
docker compose -f compose.yaml --env-file .env pull hub
docker compose -f compose.yaml --env-file .env up -d --no-deps hub
docker compose -f compose.yaml --env-file .env ps
docker compose -f compose.yaml --env-file .env logs hub
```

If installation used `-p` or additional `-f` files, retain them in the same order.
Do not start a different Compose project or attach empty replacement volumes.
Check `/api/health`, startup migration results, the served UI and sign-in.
Changing `.env` requires recreation with `up`; `restart` alone does not load it.

For agents, set the target `DOCKLET_AGENT_IMAGE` in the agent installation's env
file, then use the exact commands shown by the hub in Hub settings › Updates.
Those commands include the recorded project name, config files, env file and
service. For an unchanged generated agent project, the equivalent is:

```sh
docker compose -f compose.yaml --env-file .env pull agent
docker compose -f compose.yaml --env-file .env up -d --no-deps agent
```

Keep the agent's token, directories, data and file-owner settings. Wait for a
successful hub health check; `update-required` clears after compatibility is
confirmed. Agents below contract 18, or with an unexpected fingerprint, retain
only health/version and update recovery access until then. Contract-18 and
contract-19 agents keep ordinary actions but need the update for optional modules
and peer-stack confirmations (see [compatibility](compatibility.md)).

Upgrading to 1.2.0: back up the hub database first, because migration 006 adds two
runtime receipt columns at startup; then update every agent to 1.2.0.

Upgrading to 1.3.0: there is no migration and no new environment variable. Update
every agent to 1.3.0 afterwards. Older agents report an externally changed env
file without revisions, so the hub offers no restore consent for their stacks, and
they keep the earlier peer stack confirmation. A stack started with an external
env file becomes readable after the update; deploy it once from Docklet to record
a new update baseline.

Upgrading to 1.4.0: migration `007_tailnet_route` adds route and node columns to
hosts; back up the hub first. New optional variables are
`DOCKLET_BACKUP_VOLUME_NAME` (with the one-release alias
`ARCANE_BACKUP_VOLUME_NAME`), `DOCKLET_IN_CONTAINER` (replacing
`ARCANE_IN_CONTAINER`, which stays as an alias for one release) and the
`TAILSCALE_*` settings, all documented in `.env.example`; nothing changes until you enable the Tailscale route, which needs
`EDGE_MTLS_MODE=disabled`. Update every agent to 1.4.0 afterwards. Agents on
contract 18 to 20 keep working and report a deploy without a restore point with
the generic hint instead of the first-deploy reason.

Upgrading to 1.5.0: there is no migration and no new environment variable. Update
every agent to 1.5.0 afterwards. Agents on contract 18 to 21 keep working; their
candidate scans show no counts until they are updated.

Upgrading to 1.6.0: there is no migration and no new environment variable. Update
every agent to 1.6.0 afterwards. Agents on contract 18 to 22 keep working; they
show no update explanation before a refusal until they are updated. A Tailscale
OAuth client with only `tag:docklet-hub` needs the owner chain from the setup
policy snippet (`tag:docklet-hub` owns `tag:docklet-agent`); existing setups keep
working.

Upgrading to 1.7.0: there is no migration and no new environment variable, and
the agent contract stays 23. Update every agent to 1.7.0 afterwards so hub and
agents share one version; the host cards then show each agent as current.
Agents on 1.6.0 keep working unchanged.

Upgrading to 1.8.0: there is no migration and no new environment variable. The
agent contract moves to 24; agents on 1.6.0 and 1.7.0 (contract 23) keep
working, but their own local job runs show no progress counts until they are
updated. Update every agent to 1.8.0 afterwards so hub and agents share one
version.

Upgrading to 1.9.0: migration `008_image_build_dates` adds two nullable build
time columns to stored update checks; back up the hub first. There is no new
environment variable and the agent contract stays 24. Stored checks show build
dates after their next update check; agents on 1.6.0 to 1.8.0 keep working and
their rebuilds show the deploy and check dates instead until they are updated.

Upgrading to 1.10.0: there is no migration and no new environment variable. The
agent contract moves to 25 and the minimum stays 18. Agents on 1.6.0 to 1.9.0
keep working; until they are updated, their proxy writes still refuse targets
with extended attributes and a metadata-loss confirmation to them is answered
with `agent.update-required`. Update every agent to 1.10.0 after the hub.

Upgrading to 1.11.0: migration `009_image_update_age` adds the image
observation column and the first-seen table on hub and agent databases; back up
the hub first. Forwarded client addresses now trust only proxies listed in
`TRUSTED_PROXIES`; private, loopback and link-local peers are no longer trusted
implicitly. Before upgrading, list your reverse proxy's range there, or the hub
records the proxy's address as the client. The optional variable
`UPDATE_MINIMUM_AGE_DAYS` (default 0, off) sets the minimum image age for
scheduled updates. The agent contract moves to 26 and the minimum stays 18.

Update the hub first. On the 1.11.0 hub, "Update everything" updates every
eligible agent in one step and names each skipped host with its reason. An agent
skipped while offline or busy can be updated later with **Update agent**; a
manual or custom installation follows [Upgrade manually](#upgrade-manually); an
agent already on 1.11.0 needs nothing. Agents on 1.6.0 to 1.10.0 keep working;
until they are updated:
- log reads that end in the past (Disruptions windows, pattern custom ranges and
  bin reads) need the agent to apply the new `until` bound;
- age-gated stack updates skip them, and with a minimum image age, container
  candidates whose check reply lacks the platform manifest wait with unknown age;
- they keep the hard-linked proxy directory read refusal fixed by #665 and miss
  the other executor fixes of this release.

Upgrading to 1.12.0: migration `010_stop_acknowledgement` rekeys
`runtime_stop_intents` to the container's start generation on the hub and on
every agent. Before upgrading, back up the hub database and, with each agent
stopped, copy the host directory mounted as its `/app/data`. Migrations only move forward,
and 1.11.0 refuses a schema 10 database: going back to 1.11.0 requires restoring
the hub's pre-upgrade backup and each agent's pre-upgrade data. A stop intent
from 1.11.0 is converted at the first sample when its container has not started
again since the stop, so those stopped stacks stay grey; intents for containers
that were restarted or removed in the meantime are dropped.

There is no new environment variable. The agent contract moves to 27 (additive)
and the minimum stays 18. The release default tools helper is now
`docklet-tools` 0.3.0 (acfs v0.10.4) on hub and agents. An explicit
`TOOLS_IMAGE` or per-environment `toolsImage` override still wins, including a
pin to 0.2.0 or another older helper; only a stored `toolsImage` of exactly
`ghcr.io/florianfinn/docklet-tools:0.1.0` is still reset to the default at
startup, so pin 0.1.0 with its digest. A deploy or redeploy refused because
env-file attribution is unavailable now fails before the deploy point and no
longer reports a `pointCode`.

Update the hub first, then update every agent to 1.12.0 with "Update
everything" or **Update agent**; a manual or custom installation follows
[Upgrade manually](#upgrade-manually). Agents on 1.6.0 to 1.11.0 keep working;
until they are updated:
- a stop on their hosts follows the earlier rule: the intent uses the start
  time instead of the start generation, and a stack stop does not acknowledge
  members that had already exited, so those can stay red;
- when their container listing fails, deploy, redeploy, service update and
  image lifecycle keep the earlier fallback instead of refusing with
  `compose.env-attribution-unavailable`;
- their default volume helper stays the one of their release (0.2.0 with acfs
  v0.6.2) unless an override selects another;
- project file copies, backups and restores still fail on files with set-ID or
  sticky bits, and they miss this release's dependency security updates and
  other agent fixes.

Image update rows that an earlier release overwrote with another platform's
check keep that platform until the next check rewrites them.

Upgrading to 1.13.0: 1.13.0 adds no migration and no environment variable
since 1.12.0, so hub and agent databases already on 1.12.0 stay at schema 10. A
hub or agent upgraded directly from an earlier release still runs the
migrations of the releases in between; follow their notes above, including
their backups. Before upgrading, back up the hub database and, with each agent
stopped, copy the host directory mounted as its `/app/data`. To go back to
1.12.0, the conservative path is to restore those copies with the 1.12.0 image
pins; it discards every database change made after the copies. This rollback
path was not tested.

The agent contract moves from 27 to 29 in two additive steps and the minimum
stays 18:
- Contract 28 lets an `outside-project` update refusal name the literal
  `env_file`, `configs.file` or `secrets.file` path written in the Compose file,
  up to 512 bytes. Resolved inputs, longer paths and older agents keep the
  generic text.
- Contract 29 adds rebuild advice to local images. It appears only while
  vulnerability management is enabled, for users who may read
  vulnerabilities, when the image's latest completed scan has fixable, not
  ignored High or Critical findings, or known-exploited ones while threat
  intelligence is enabled. Stack service advice also needs a checked-local
  observation of the running image. Rebuild advice is a recommendation only;
  it never counts as an update and offers no update, pull or patch action.

The release default tools helper stays `docklet-tools` 0.3.0.

Update the hub first, then update every agent to 1.13.0 with "Update
everything" or **Update agent**; a manual or custom installation follows
[Upgrade manually](#upgrade-manually). Agents on 1.6.0 to 1.12.0 keep working;
until they are updated:
- their hosts show local images as plain "Local" without rebuild advice;
- the managed stack check on their hosts does not observe build-only Compose
  services under Docklet's build tag;
- the hub never sends them the new local-only host check, so it records no
  local-only observations for untracked Compose images on those hosts;
- an `outside-project` update refusal on their hosts never names the Compose
  input;
- their `outside-project` pre-scan still refuses updates because of `env_file`
  entries in unused `x-*` blocks, services in inactive profiles, and top-level
  `configs` or `secrets` files no active service uses;
- on a containerd image store with Docker API 1.53 or later, they keep the
  previous classification rule for built or loaded images instead of using the
  missing pull identity as local provenance;
- an image operation on their hosts does not retry a transient daemon `Info`
  failure at its start.

Updated agents narrow the `outside-project` pre-scan by profiles and resource
references only when the primary Compose file alone is loaded and can be read
literally. With an override file, a `COMPOSE_FILE` selection, interpolated
references or YAML the scan cannot narrow safely, the scan stays conservative
and can still refuse.

Hub-side changes need no agent update: the stack Start, Stop and Restart
actions stay locked until the stack read after a settled run, the vulnerability
detail layout, runtime-only stacks under Stacks › Updates and the dashboard
updates link.

Upgrading to 1.14.0: 1.14.0 adds no migration and no environment variable
since 1.13.0, so hub and agent databases already on 1.13.0 stay at schema 10. A
hub or agent upgraded directly from an earlier release still runs the
migrations of the releases in between; follow their notes above, including
their backups. Before upgrading, back up the hub database and, with each agent
stopped, copy the host directory mounted as its `/app/data`. To go back to
1.13.0, the conservative path is to restore those copies with the 1.13.0 image
pins; it discards every database change made after the copies. This rollback
path was not tested.

The agent contract moves from 29 to 30 in one additive step and the minimum
stays 18. Contract 30 adds two things:
- "Continue without waiting for health" for a plain deploy or redeploy. It is
  offered only during the run's final health wait: after Compose's
  `depends_on` waits have passed, the previous configuration baseline has been
  invalidated and the wait has been set up. For a remote host the hub sends
  the control only over the Direct or Edge connection whose admitted agent
  session reported contract 30. A failure result that the wait reaches first
  wins, and the skip is then refused. A run that settles successfully after a
  skip carries the warning `deploy.health-wait-skipped` and saves no new
  configuration baseline; the previous restore point stays. Stack updates of
  that stack stay unavailable (`update.baseline-unavailable`) until a verified
  deploy, restore or recovery saves a baseline again. Updates, restores and
  recovery keep Compose's own health wait and never offer the control.
- A `compact` option for the full vulnerability list
  (`vulnerabilities/all?compact=true`), which omits each row's description and
  references but keeps every row. The security page always requests it; the
  advisory detail still returns both fields. The hub's 32 MiB limit for
  relayed Direct and Edge agent replies still applies: a remote host whose
  full list exceeded it becomes readable once its agent runs contract 30 and
  the compact list fits within the limit.

The release default tools helper stays `docklet-tools` 0.3.0.

Update the hub first, then update every agent to 1.14.0 with "Update
everything" or **Update agent**; a manual or custom installation follows
[Upgrade manually](#upgrade-manually). Agents with contract 18 to 29 and their
expected schema fingerprint (see [compatibility](compatibility.md)) keep
working. Until they are updated:
- "Continue without waiting for health" is never sent to them. When the hub
  knows the agent's older contract and a cancellable deploy or redeploy shows
  a service still waiting for health, the control is shown disabled with its
  reason;
- they ignore `compact` and send full vulnerability rows, so a host whose full
  list exceeds 32 MiB keeps showing "Scan data unavailable";
- deploy and redeploy rows from their hosts carry no image outcome per
  service, no failing service and reason after a failed health wait, no
  one-shot "Not completed in time" wording, and a truncated service list does
  not keep failing services in preference to others. Without such a failure row the admin diagnostics
  (Health tab link and latest probe line) do not appear either;
- after a successful update on their hosts, the updated service's row does
  not read "New image";
- their runtime detail does not report a service as removed after a
  confirmed container absence, so the stack page shows such services as
  stopped;
- their lifecycle snapshots still lose Compose's default `true` for short
  bind mounts and `env_file` `required`, so stack updates and restores of
  stacks with a short bind mount such as `./data:/data` can still fail with
  `update.target-changed`;
- their stack updates and restores still refuse stacks whose Compose file
  reads an env file beside the stack directory, such as `env_file: ../.env`
  from a subfolder (`update.image-binding-unsupported`, reason
  `outside-project`). Compose can still deploy such a stack, but the old agent
  cannot capture a lifecycle baseline for it, and the deploy result records
  `update.baseline-unavailable`. Its updates stay unavailable until the agent
  is updated and a verified deploy captures a baseline.

Updated agents accept an env file beside the stack directory only while it
resolves inside the projects directory and fits the existing 4 MiB capture
budget together with the stack's other recorded files. Snapshots taken under
this rule record such a file by path and SHA-256, never its content; Docklet
never writes or restores it and refuses an update, restore or recovery after
it changed. A restore point recorded before 1.14.0 can hold an in-stack file
under a path that Compose now resolves beside the stack; restoring that point
writes the in-stack file back with its recorded bytes. When an update is
refused because the baseline is missing, a verified deploy captures one. When
it is refused because a recorded input such as a beside-stack env file
changed, either return the input to its recorded state (its recorded bytes,
or removed again if it was absent at capture) or run a verified deploy to
adopt the change. `configs`, `secrets` and `label_file` must still stay
inside the stack directory.

Hub-side changes need no agent update: the runtime sender no longer cuts a slow
Direct agent update preflight after the shared 10 second HTTP timeout, the
security page and stack overview fixes, the network topology's hidden stopped
containers, the Update radar's scheduled auto-updates, the hub-clock action
timers, the probe-line redaction in the browser, and the installable web app.
The web app manifest and icons are static bundle files served without a
session. Serve the hub over HTTPS to install it as an app; browsers may also
offer installation on a local loopback address.

Upgrading to 1.15.0: 1.15.0 adds no migration and no environment variable
since 1.14.0, so hub and agent databases already on 1.14.0 stay at schema 10. A
hub or agent upgraded directly from an earlier release still runs the
migrations of the releases in between; follow their notes above, including
their backups. Before upgrading, back up the hub database and, with each agent
stopped, copy the host directory mounted as its `/app/data`. To go back to
1.14.0, the conservative path is to restore those copies with the 1.14.0 image
pins; it discards every database change made after the copies. This rollback
path was not tested. The agent contract stays 30 and the minimum stays 18. The
release default tools helper stays `docklet-tools` 0.3.0.

"Update everything" is now called "Update hub and agents" and sits under
**Docklet version** in Hub settings › Updates. Its start request takes an
optional `requestId`, which the run status echoes. The new administrator-only
route `GET /system/upgrade/all/preview` lists, on a current hub, the enabled
and compatible agents whose readable version is below the target, the agents
that qualify the hub to start a combined update; the web offers the action on
a current hub only when one of them also reports an available update of its
own. Both are hub-side API additions; a web bundle of 1.15.0 needs a 1.15.0
hub.

Update the hub first, then update every agent to 1.15.0 with "Update hub and
agents" or **Update agent**; a manual or custom installation follows
[Upgrade manually](#upgrade-manually). On the host that runs a stack update, a
verified update now clears a service's stored update check when that check's
candidate is the image the update installed, matched by the image's
store-native key. A check for a newer candidate, a legacy check without
platform, or a check that ran during the update can still show an update
(#803). Agents with contract 18 to 30 and their expected schema fingerprint
keep working; until they run 1.15.0, a stack updated on their host can keep
showing its installed update until a later successful update check of that
stack. The other changes are hub-side: the grouped update policies, the update
confirmation and agent progress view, the install-app control in
Settings › Appearance, and the chart and scan history fixes.

Upgrading to 1.16.0: 1.16.0 adds no migration and no environment variable
since 1.15.0, so hub and agent databases already on 1.15.0 stay at schema 10. A
hub or agent upgraded directly from an earlier release still runs the
migrations of the releases in between; follow their notes above, including
their backups. Before upgrading, back up the hub database and, with each agent
stopped, copy the host directory mounted as its `/app/data`. To go back to
1.15.0, the conservative path is to restore those copies with the 1.15.0 image
pins; it discards every database change made after the copies. This rollback
path was not tested. The agent contract becomes 31 and the minimum stays 18;
see [compatibility](compatibility.md). The release default tools helper stays
`docklet-tools` 0.3.0.

Update the hub first, then update every agent to 1.16.0 with "Update hub and
agents" or **Update agent**; a manual or custom installation follows
[Upgrade manually](#upgrade-manually). A 1.16.0 web bundle needs a 1.16.0 hub.
Agents with contract 18 to 30 and their expected schema fingerprint keep
working, but the stack and image work below runs on the host that executes it,
so a remote host gets it only with its 1.16.0 agent:

- Image drift: a service whose `image:` uses a variable and whose containers
  run a reference that neither the definition resolves to nor Docklet last
  deployed is shown as drifted. Every Compose up except restore that would
  recreate it refuses with `compose.image-drift` unless the request carries
  consent matching the running references shown. When the web knows the
  refused request, as for Deploy, Redeploy and Start, it offers "Deploy with
  definition images" and retries with that consent, unless a drifted service
  runs more than four references; otherwise, for example after **Save &
  redeploy** in the editor or for a run the web did not start, it shows only
  the remedy. Manual and scheduled image updates and the source-edit update
  take no consent: when they would recreate a drifted service, resolve the
  drift (a `.env` beside the Compose file, or Shut down and deploy
  again) before retrying them. Once the host that runs a stack is on 1.16.0,
  that stack can show drift right away. A host on an older agent shows no
  drift and does not guard its deploys.
- Rebuild and deploy, for stacks with Compose build services. For a remote
  agent below contract 31 the hub refuses it with
  `deploy.rebuild-unsupported-agent` before sending the execution request.
- Stack update checks take the project's install fence, so a check that
  observed the image from before a verified update no longer replaces the
  acknowledged row of that service. When a stored check's candidate matches
  the image a version update installed, the acknowledgement also stores the
  deployed definition's repository and tag, so the service reads current
  afterwards. A missing check, a legacy check without platform and a check
  for a newer candidate keep their state until the next update check.
- A failed image check no longer invalidates update results newer than it.
- The runtime keeps the lifecycle record of the run it executed instead of
  overwriting it with a generic one.
- Deploy progress carries a `builds` flag, so the web keeps the build column
  for services beyond the shown rows.
- A Redeploy with explicit pull policy `never` uses local images only.
- Recognised typed failures of a run carry a code, and the run dialog shows a
  translated reason for it. Uncoded frames, unknown codes and translations
  whose parameters are unavailable show the producer's text, as do frames
  from older agents.

The other changes are hub-side or web-only: the security overview and its
links to stacks, containers and updates, the advisory status line, the split
dashboard ring segments, and the rendering of the drift badge in the stack
list, the merged drift confirmations and the build column.

Upgrading to 1.17.0: 1.17.0 adds no migration and no environment variable
since 1.16.0, so hub and agent databases already on 1.16.0 stay at schema 10. A
hub or agent upgraded directly from an earlier release still runs the
migrations of the releases in between; follow their notes above, including
their backups. Before upgrading, back up the hub database and, with each agent
stopped, copy the host directory mounted as its `/app/data`. To go back to
1.16.0, the conservative path is to restore those copies with the 1.16.0 image
pins; it discards every database change made after the copies. This rollback
path was not tested. The agent contract stays 31 and the minimum stays 18; see
[compatibility](compatibility.md). The release default tools helper stays
`docklet-tools` 0.3.0.

Update the hub first, then update every agent to 1.17.0 with "Update hub and
agents" or **Update agent**; a manual or custom installation follows
[Upgrade manually](#upgrade-manually). A 1.17.0 web bundle needs a 1.17.0 hub.
The stack layout below runs on the host that executes it, so a remote host gets
it only with its 1.17.0 agent:

- A stack root's `.env` may select its Compose file in a subfolder inside the
  root, for example `COMPOSE_FILE=repo/docker-compose.yml`. Docklet then reads
  the root `.env` for interpolation and `COMPOSE_*`, resolves relative paths
  from the Compose file's directory, and supports update checks, service
  updates and restore points for that file. A selection outside the stack root
  stays refused, and the stack view now says why. An agent before 1.17.0
  keeps refusing such a stack: deploys and redeploys fail with
  `runtime.target-unavailable`, and image updates and restores answer
  `update.image-binding-unsupported` with the advice to update the agent.
- Discovery registers such a root as one stack. If Docklet had registered the
  subfolder itself (for example `<root>/repo`), a sync on the host that runs
  the stack that registers the root also removes that subfolder record, unless
  the cleanup safety guard holds back the whole pass (more than one removal
  and more than half of the candidates). Only the record goes: nothing is
  stopped and no file changes. The root starts with fresh history. Restore
  points of the removed record are not transferred to the root; they remain
  as orphaned points that an administrator can list and delete.
- Containers started by `docker compose` from the root are attributed by their
  Compose project name. When the Compose file sets no top-level `name:` and
  Docklet's stored name differs, those containers remain unattributed to the
  stack.

The editor names the selected file, saves it in its subfolder, and the file
browser refuses to rename, move or delete that file or a folder containing it.

Upgrading to 1.18.0: 1.18.0 adds no migration and no environment variable
since 1.17.0, so hub and agent databases already on 1.17.0 stay at schema 10. A
hub or agent upgraded directly from an earlier release still runs the
migrations of the releases in between; follow their notes above, including
their backups. Before upgrading, back up the hub database and, with each agent
stopped, copy the host directory mounted as its `/app/data`. To go back to
1.17.0, the conservative path is to restore those copies with the 1.17.0 image
pins; it discards every database change made after the copies. This rollback
path was not tested. The agent contract moves from 31 to 32; contract-31 agents
stay compatible and the minimum stays 18; see
[compatibility](compatibility.md). The release default tools helper stays
`docklet-tools` 0.3.0.

Update the hub first, then update every agent to 1.18.0 with "Update hub and
agents" or **Update agent**; a manual or custom installation follows
[Upgrade manually](#upgrade-manually). A 1.18.0 web bundle needs a 1.18.0 hub.
Update checks, the image variable rules and the `.env` rewrite run on the host
that executes the stack, so a remote host gets them only with its 1.18.0 agent:

- An image without update labels on a complete stable version tag (`1.2.3`,
  `v1.2.3`, `2026.8.6`) is now checked for newer patch and minor versions.
  A different major version, a prerelease or a minor step below 1.0 still
  needs an explicit constraint or tag pattern. After the upgrade the first fresh
  check can raise the update count once; earlier checks under the old digest
  default do not mean a version is current.
- Automatic and scheduled policies install a version step only for services
  and containers with an explicit strategy, constraint or tag-pattern label.
  Without one they install same-tag rebuilds only, and only when no newer
  allowed version exists; a re-pushed current tag is not rebuilt automatically
  while a newer version is available. The job shows the pending version with
  the reason.
- An `image:` that takes its value from one Compose variable, either the whole
  reference (`${IMAGE}`) or the tag after a literal repository
  (`registry.example.com/app:${TAG}`), shows an available update with a manual
  hint naming the variable, the new value and the file. Other shapes and values
  from other inputs (recorded env files, `COMPOSE_ENV_FILES`, process
  variables, a linked `.env`) show the update with a hint to change the image
  manually.
- With the service label `docklet.update.env-write: "true"` Docklet applies
  such an update itself by changing only that assignment in the stack's own
  `.env` (a regular, unlinked file in the stack root), or by appending it when
  the variable has only a default. It first proves that nothing else in the
  effective configuration changes; services that share the variable must all
  be opted in, selected together and need the same value. Otherwise the update
  is refused and the hint stays. The restore point brings back the old file
  and image. See [image versions and variable-bound updates](design/image-versions-and-variable-updates.md).
  An agent before 1.18.0 keeps the earlier refusal text for these services.
- Every interpolated `image:` is drift-guarded: a redeploy that would replace
  the running image with a different one (for example an unset variable with a
  fallback) is refused with `compose.image-drift` unless the drift is
  confirmed. A running image that matches Docklet's last deployment is exempt
  only when every value came from the stack's own `.env`.

Upgrading to 1.19.0: 1.19.0 adds no migration and no environment variable
since 1.18.0, so hub and agent databases already on 1.18.0 stay at schema 10. A
hub or agent upgraded directly from an earlier release still runs the
migrations of the releases in between; follow their notes above, including
their backups. Before upgrading, back up the hub database and, with each agent
stopped, copy the host directory mounted as its `/app/data`. To go back to
1.18.0, the conservative path is to restore those copies with the 1.18.0 image
pins; it discards every database change made after the copies. This rollback
path was not tested. The agent contract moves from 32 to 33; contract-32 agents
stay compatible and the minimum stays 18; see
[compatibility](compatibility.md). The release default tools helper stays
`docklet-tools` 0.3.0.

Update the hub first, then update every agent to 1.19.0 with "Update hub and
agents" or **Update agent**; a manual or custom installation follows
[Upgrade manually](#upgrade-manually). A 1.19.0 web bundle needs a 1.19.0 hub.
The following fixes run on the host that executes the stack, so a remote host
gets them only with its 1.19.0 agent:

- When a scheduled update or **Update with check** fails after an opted-in
  `.env` rewrite, automatic recovery can again restore the old `.env` (or
  remove one the update created) and redeploy, as long as the restore point and
  files still match. In 1.18.0 it settled as `restore.unavailable` and left the
  new value. Until a host runs the 1.19.0 agent, do not opt a stack on it into
  `docklet.update.env-write`; for a stack already opted in on a 1.18.0 host,
  remove the label and save the Compose file until that host is upgraded.
- A deliberate restore of a stack that never opted into the `.env` rewrite is no
  longer refused when the projects directory has a symlinked path component.
- The drift confirmation says when "Deploy with definition images" may build
  the definition image from source (a `build:` section and a missing definition
  image).
- A manual image update rechecks image drift on the executor for the selected
  services before any effect, so it can now be refused with
  `compose.image-drift` even after the preflight accepted it. Resolve the drift
  and retry.

The web interface is calmer; no feature is removed. Secondary details move
behind info icons, "+N" lists and collapsed sections. In the Focus run window,
the Deployments history and the action center, a failed run's raw output starts
collapsed when a confirmed failure shows a specific reason there; Timeline and
Console keep it open.
Pull & Redeploy in the stack header now asks for confirmation before it
recreates the containers. A Compose service container without its own update
check can show a matching, current check of its stack service, marked "Stack
check". See [calm UI](design/calm-ui.md).

Upgrading to 1.19.1: 1.19.1 is a patch release with no migration, no
environment variable and no contract change since 1.19.0; databases stay at
schema 10 and the agent contract stays 33. Back up as for 1.19.0 before
upgrading; to go back, restore those copies with the 1.19.0 image pins (not
tested). Update the hub first, then every agent to 1.19.1.

- A stack or service update shows the planned service rows in the run window
  from the first image pull (up to the existing 64-row limit), instead of adding
  one row per pull. This runs on the host that executes the stack, so a remote
  host gets it with its 1.19.1 agent.
- The stack update dialog explains only what blocks the selected update, plus
  drift and services with a pending update. A service whose image comes from an
  `.env` variable shows an instruction; in the whole-stack view a supported
  variable binding can offer a shortcut that selects that service in the same
  dialog. In the stack list, the hover action reads **Review updates**.

Upgrading to 1.19.2: 1.19.2 is a patch release with no migration, no
environment variable and no contract change since 1.19.1; databases stay at
schema 10 and the agent contract stays 33. Back up as for 1.19.0 before
upgrading; to go back, restore those copies with the 1.19.1 image pins (not
tested). Update the hub first, then every agent to 1.19.2.

- The dashboard situation headline counts only operational items (offline
  hosts, crashed containers, unhealthy services, failed actions, disk, major
  updates, containers of unknown origin); security findings no longer set its
  count, colour or first item. The security chip counts affected images instead
  of single findings and is amber while any image has critical or high
  findings. This changes only the hub web interface.

Upgrading to 1.20.0: 1.20.0 is a minor release with no migration, no
environment variable and no contract change since 1.19.2; databases stay at
schema 10 and the agent contract stays 33. Back up as for 1.19.0 before
upgrading; to go back, restore those copies with the 1.19.2 image pins (not
tested). Update the hub first, then every agent to 1.20.0. The changes are in
the hub web interface only:

- Local sign-in returns to the page that required it, with its query and hash,
  also after a session expires. Only in-app pages count; anything else opens
  the dashboard as before.
- Every displayed time follows the hub time zone (Settings → General → Time
  zone), not the browser's zone. This includes backups and backup checks, logs
  and pattern mode, the disruptions page, Deployments, history axes and
  security scan days.
  The default name of a restored volume uses the hub's calendar day.
- The disruptions page says "Container no longer exists" only after the host
  answered with a current inventory; a host still loading or unavailable is
  named as such.
- A health deep link keeps the selected service in view while the tab loads,
  until you scroll; a missing availability history is explained.
- A refused command on a busy target toasts "Target busy" (or "Still
  cancelling") with the explanation once below it.
- Compose containers without a Docklet stack form their own group in the
  dashboard fleet ring, and a crashed one counts as a runtime failure.
- Overview lists switch reliably between table and cards after web fonts load.

Upgrading to 1.21.0: 1.21.0 is a minor release with no migration and no
environment variable since 1.20.0; databases stay at schema 10. The agent
contract moves from 33 to 34; contract-33 agents stay compatible and the
minimum stays 18; see [compatibility](compatibility.md). Back up as for 1.19.0
before upgrading; to go back, restore those copies with the 1.20.0 image pins
(not tested).

Update the hub first, then every agent to 1.21.0. A 1.21.0 agent behind a
1.20.0 hub is refused until the hub is updated. Update checks, the Compose
image writer, pin pulls and the stack details run on the host that executes the
stack, so a remote host gets these changes only with its 1.21.0 agent; until
then its update dialog shows the general checking text:

- While an update starts, the update dialog lists the selected services with
  their check state (waiting, checking, update found, up to date, check
  failed). Only the service whose own lookup failed is marked failed.
- Pin downloads show progress per service: two services bound to one image no
  longer share a completed download, and a failed pull shows no completed
  download.
- **Update Docklet** on a hub whose Compose file has a literal `image:` line
  now ends with "This Compose layout cannot be replayed safely" instead of
  "Unknown error"; an agent update refused for the same reason names it too.
  Until the hub container is recreated, Settings › Updates shows a hint instead
  of the button, with the `image: ${HUB_IMAGE:-…}` line the in-app update
  needs.
- YAML anchors, aliases and merge keys elsewhere in a Compose file no longer
  block in-place image updates. An image whose own path uses an anchor, alias
  or merge key is still refused for that service, with a text naming the
  cause.
- A stack whose root selects a Compose file in a subfolder shows a hint when
  its containers run under a different Compose project name, with the remedy.
- After a lost reply, **Update everything** stays disabled for up to 60 s while
  the page looks for its own plan instead of offering a second start; an agent
  whose registry lookup fails right after the hub restart is retried instead of
  skipped.
- Scheduled updates held back by the minimum image age name the cause (image
  too young, age unknown, agent too old) where the hub knows it, and an invalid
  stored minimum age no longer breaks Settings › Updates.

Upgrading to 1.22.0: 1.22.0 is a minor release with no migration and no
environment variable since 1.21.0; databases stay at schema 10. The agent
contract moves from 34 to 35; contract-34 agents stay compatible and the
minimum stays 18; see [compatibility](compatibility.md). Back up as for 1.19.0
before upgrading; to go back, restore those copies with the 1.21.0 image pins
(not tested).

Update the hub first, then every agent to 1.22.0. A 1.22.0 agent behind a
1.21.0 hub is refused until the hub is updated. The drift check, container
actions, file reads and the Compose label edit run on the host that executes
the stack, so a remote host gets these changes only with its 1.22.0 agent;
until then it keeps the earlier refusals and the editor draft:

- When Docklet cannot check whether the running images differ from the Compose
  file (an unreadable compose file, deployment baseline or container list),
  deploy, start, redeploy, rebuild, bulk deploy and the stack update dialog name
  the reason and proceed after confirmation. A drift list cut at four running
  images can now be confirmed too. A recorded `--env-file` attribution still
  blocks, and container redeploy and scheduled updates still refuse.
- Start, stop and restart of a container whose Compose project no Docklet stack
  owns show a warning and run after confirmation; Docklet locks only that
  container. Recreate, update and restore stay refused.
- Removing a host lists runs whose outcome is unknown and releases them with one
  confirmation. A run that is still running or dispatching on a reachable host
  keeps blocking.
- An agent restart offers **Restart anyway** when the backup state cannot be
  read; a running backup or restore still refuses.
- An unreadable `.env` or `env_file` is named with the uid and gid Docklet runs
  as, in the editor, on stack down and in the update dialog, instead of a
  general error or "configuration changed". A self-update that cannot read its
  own files says so and is offered again once the permission is fixed.
- The switch in a service's update detail lets Docklet set that service's image
  variable directly: it writes only the `docklet.update.env-write` label line
  and shows a conflict if the file changed meanwhile.

Upgrading to 1.22.1: 1.22.1 is a patch release with no migration, no
environment variable and no contract change since 1.22.0; databases stay at
schema 10 and the agent contract stays 35. Back up as for 1.19.0 before
upgrading; to go back, restore those copies with the 1.22.0 image pins (not
tested). Update the hub first, then every agent to 1.22.1.

- The stack update dialog names an unreadable `env_file` before the update is
  sent, relative to the stack or to the projects directory, instead of a
  general restore-point error. The read runs on the host that holds the stack,
  so a remote host names the file once its agent runs 1.22.1.
- The container page leaves "Running" right after a stop or another container
  action ends, without a reload.
- Settings → Updates shows **Update hub and agents** as a highlighted card
  above the host cards. A combined hub and agent update started in the browser
  tab stays on one full-screen view until every agent has settled: the hub
  step no longer ends on a done screen with a countdown. The loader bar leaves
  its track completely, and the loader fades into the logo at the end. These
  changes are in the hub web interface only.

Upgrading to 1.23.0: 1.23.0 has no migration, no environment variable and no
contract change since 1.22.1; databases stay at schema 10 and the agent
contract stays 35. Back up as for 1.19.0 before upgrading; to go back, restore
those copies with the 1.22.1 image pins (not tested). Update the hub first,
then every agent to 1.23.0.

- The `container_unhealthy` notice for a failing healthcheck adds a line
  `Last check output: …` with the trimmed output of the last check run (one
  line, at most 200 characters). The hub reads it through the existing agent
  container read, so agents need no update for it. A container whose unhealthy
  period got a notice gets one recovery notice on the same subscription when it
  runs again ("is healthy again" or "is running again").
- The full-screen agent view of a combined hub and agent update waits for the
  host list before it shows its rows, and while the plan still finishes the hub
  step it says so. The host list shows an agent's new version right after a
  healthy agent update instead of at the next health check.

Upgrading to 1.24.0: 1.24.0 has no migration, no environment variable and no
contract change since 1.23.0; databases stay at schema 10 and the agent
contract stays 35. Back up as for 1.19.0 before upgrading; to go back, restore
those copies with the 1.23.0 image pins (not tested). Update the hub first,
then every agent to 1.24.0.

- Snapshot downloads from Edge hosts start at once and stream, without the
  512 MiB limit and for up to 30 minutes. This needs the 1.24.0 hub and the
  1.24.0 agent on that host; with an older agent the hub keeps the prepared
  download with its limit. The web interface uses the browser download for Edge
  hosts too, so a refusal appears as a failed download.
- The Tailscale connection settings can remove the saved credential. This turns
  the route off and keeps the hub's tailnet identity.
- Discord targets show deploy, backup, host offline, Auto Heal, sustained load
  and container unhealthy notices as cards that link to the affected container
  or stack. Other channels keep the text.
- If live updates arrive late behind two chained nginx proxies, see
  [Chained proxies](deployment/reverse-proxy.md#chained-proxies).

Upgrading to 1.24.1: 1.24.1 is a patch release with no migration, no
environment variable and no contract change since 1.24.0; databases stay at
schema 10 and the agent contract stays 35. Back up as for 1.19.0 before
upgrading; to go back, restore those copies with the 1.24.0 image pins (not
tested). Update the hub first, then every agent to 1.24.1. All changes are in
the web interface, which the hub serves.

- A stack with exactly one pending update, no image drift and an available
  drift check starts from the update hover card in the stack list and the stack
  header with one click, without a second confirmation. The update dialog opens
  when something needs a decision, the stack read after the click shows another
  update or only an older saved host answer, or the host refuses.
- The hover card in the stack list and the update dialog name updates blocked by
  image variables. A failed check counts only for the image it concerns, not for
  the whole stack.
- The stack update dialog and the run dialog keep one size from the check to the
  result; long content scrolls inside. Only raw output you open enlarges the run
  dialog. The timeline and console designs keep their large format.
- "Refresh run" appears only while a run's outcome is unconfirmed or its
  permissions could not be read; other runs update live.

Upgrading to 1.25.0: a security release with migration 011 (schema 11) on the hub and on
every agent, agent contract 36 and encrypted Hub archive copies. Copy the databases of
the hub and of every agent first; 1.24.1 cannot open them afterwards. Then update the hub,
then every agent, and save the new copy key. Read [Upgrade to 1.25.0](upgrade-1.25.md).

## Recover a failed in-app update

The helper keeps a per-operation backup beside the interpolation env file:
`<env-file>.docklet-previous.<opId>`, normally `.env.docklet-previous.<opId>`.
Its result remains at `/app/data/self-update/<opId>.json` in the service's data
storage. Keep both until the result and running version have been verified.

Use the recovery commands shown by the hub when it is reachable; they are built
from the recorded installation inputs. If it is down, inspect those inputs on
the host and select the backup for the failed operation. The following example
assumes the standard hub installation; replace `OPERATION_ID` before running:

```sh
cp -- .env.docklet-previous.OPERATION_ID .env
docker compose -f compose.yaml --env-file .env pull hub
docker compose -f compose.yaml --env-file .env up -d --no-deps hub
docker compose -f compose.yaml --env-file .env ps
docker compose -f compose.yaml --env-file .env logs hub
```

For an agent, run the corresponding recorded commands on its host with service
`agent`. Restore the old env only if returning to that image is appropriate:
restoring an image pin does **not** restore data or reverse migrations. Keep the
newer image and investigate if the old binary cannot open the migrated database.
If database recovery is required, use a compatible pre-upgrade archive and image.

### Offline hub database recovery

Stop the hub. Put a trusted hub archive in the backup volume under its original
server-owned `<backup-id>.tar` filename. Configure the intended compatible hub
image. If that binary cannot open the existing database, use an empty replacement
data volume and preserve the original volume; the restore command validates its
destination before replacing it. Replace `example-archive` below with the ID:

```sh
docker compose -f compose.yaml --env-file .env stop hub
docker compose -f compose.yaml --env-file .env run --rm hub restore-hub --backup-id example-archive
docker compose -f compose.yaml --env-file .env up -d hub
```

The offline command takes the lifetime lock, validates and replaces both database
files, migrates forward and revokes restored sessions. It retains safety copies
and a durable restore marker for interrupted recovery. If recovery refuses to
start, keep those files and resolve the reported error; do not delete them to
bypass validation. Provide enough local space for the archive, staging and safety
copies. See the [hub backup contract](design/hub-backup.md) for archive boundaries.

### Sign-in recovery

Use this when the administrator password is lost or a proxy setting locks you
out. Set `AUTH_RESET_ADMIN_PASSWORD` in the hub's private env file to a new
password satisfying the configured policy and leave `AUTH_MODE` empty, then
recreate the hub with the same Compose inputs. Startup resets the global
administrator's password, switches the stored sign-in to the local administrator
and revokes all sessions; an unreadable stored sign-in setting is replaced the
same way. Sign in with the administrator's username and the new password, change
the sign-in in **Settings** › **Sign-in** if needed, then remove the value and
recreate again; a value left set is applied on each startup. The setting also
supports secret files. With a non-empty `AUTH_MODE` the forced mode stays in
effect and only the password is reset.

## Upgrade from 1.0.0

1.0.0 created a built-in `arcane` administrator. After the upgrade the hub opens
first-run setup again: complete it right after the upgrade, choose the sign-in
mode and set the administrator's new username and password. Setup takes over the
existing administrator account, so hosts, stacks, settings, API keys and activity
stay; the `arcane` login and all earlier sessions stop working. If your Compose
environment sets `AUTH_MODE`, setup shows that mode locked; remove the variable to
choose the mode in setup or Settings.

## Configure the release feed

Update checks read stable published GitHub Releases of
[`florianfinn/docklet-next`](https://github.com/florianfinn/docklet-next/releases).
Drafts, prereleases and invalid tags are ignored; an empty feed or first-page
404 means no release has been published. There are no scheduled self-updates.

`DOCKLET_RELEASE_FEED_URL` optionally replaces the releases-list API URL.
HTTPS is allowed for any host. HTTP is allowed only for loopback, private-network
(RFC 1918 or RFC 4193) and link-local addresses, or hostnames resolving only to
such addresses. The rule is checked for every request and redirect.
`UPDATE_CHECK_DISABLED=true` disables release-feed requests and update actions.
To use either with the package, explicitly pass it under the hub service's
`environment`, then recreate the hub. See [the runtime reference](../.env.example).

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
