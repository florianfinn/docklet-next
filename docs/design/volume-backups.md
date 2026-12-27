<!--
Source: docklet-next/issues/283
Revision: 7ccefa10105544af6787161faaf8328e4a44b45f
Retrieved: 2026-10-28
License: Apache-2.0
Deviations: Original lifecycle, target and portable recovery rationale; M16 bind-mount and hub-copy links.; M36 #570: Docklet backup volume and runtime names.
-->

# Volume backups and recovery

Named Docker volumes use encrypted Rustic snapshots. Bind mounts use the same
lifecycle under the path rules in [bind mounts](bind-mounts.md). Each host runs its own schedules in its configured time zone,
including while the hub is disconnected. A volume has at most one policy; six-field
cron is retained for custom schedules. Retention counts scheduled snapshots per
volume across policy and target changes. Zero keeps all scheduled snapshots;
manual snapshots remain until deleted. Safety snapshots retain the newest two,
plus any snapshot pinned by an outstanding failed restore. Incomplete snapshots never
displace complete ones: they have the same limit of their own and leave once they are
older than every complete snapshot that is kept.

## Repository identity and keys

The built-in `local` destination preserves the existing `/backups` mount or
named-volume fallback. `DOCKLET_BACKUP_VOLUME_NAME` overrides the choice;
`ARCANE_BACKUP_VOLUME_NAME` remains a deprecated alias for one release (the new
name wins when both are set). Without an override, the host retains its persisted
`backupVolumeNameResolved` setting. On first use, an existing `arcane-backups`
volume wins; Docker NotFound selects `docklet-backups`. Other inspect errors and
persistence errors fail the operation without memoising a choice. The choice is
persisted only at the first named-volume fallback use, then memoised for that
process. Settings and repository metadata inspect without creating storage or
persisting a choice. Each hub and agent makes its own local choice. A `/backups`
mount always takes precedence. Its repository password is a stored recovery
key when present, otherwise the existing derivation from the host encryption key.
A derived password changes with that encryption key; a stored password stays the
same, but decrypting its database record requires the original encryption key.
Attaching an exported local key verifies the repository before storing the key;
it does not change the repository password.

Stored targets support host-local directories, existing host mounts, SMB and NFS.
Local and mount targets belong to one host; SMB and NFS targets are shared target
choices. A target ID permanently identifies one location. Moving a repository
requires a new target and a policy change. Name, credentials and mount options may
change without redirecting old snapshots. Historical consumers resolve the
backup row's destination, including retired targets, rather than the current plan.
Safety snapshots always use the owning host's built-in local destination.

Stored target repositories use `docklet-backups/<hub host ID>/volumes` below the
target root. Each has its own generated recovery key, using eight groups of six
base32 characters. An existing key can attach an existing repository. An initialized
repository that refuses a key is never initialized again or automatically re-keyed.
Export recovery keys separately from the databases and repository copies.

Credentials and stored keys are encrypted independently in each host database.
Ordinary DTOs, activities and events exclude them. Key view/export routes require
restore permission, disable caching and record a key-free audit event. Docker
operators can inspect SMB credentials in local-driver volume options; this is an
accepted operational boundary. Docklet hides target mount volumes from its generic
volume routes and redacts their `o` option as an additional serialization guard.
SMB username, password and domain values containing comma or equals are refused;
mount options use per-kind allowlists. SMB servers given as IPv6 address literals
are refused (use a host name); NFS passes IPv6 addresses through `addr=`. NFS
defaults to `hard` mounts. The hub never forwards client requests to an agent's
target-set receiver; only its own delivery reaches it.

## Distribution and admission

The hub owns a target authority UUID and monotonically increasing set version.
Host-filtered sync envelopes include the recipient's hub host ID and a hash of the
canonical non-secret content, including configuration versions. Agents apply the
set transactionally, re-encrypt secrets and retire absent definitions while
retaining their keys. Same-authority lower versions and equal versions with a
different hash are refused. A new authority or recipient host ID establishes a new
set, while immutable-location checks continue to protect previously held IDs.
The pairing credential is checked again inside the commit transaction.

Target retirement holds the hub's per-target write fence through authoritative
reference checks, commit and delivery. Policy changes and explicit manual target
admission hold the matching read fence through their response. All relevant hosts
must answer online with no policy, backup or running references before retirement.
A hub database restore regenerates only the authority before activation and keeps
the restored set counter, so target and check configuration versions remain ordered.
Newer agent copies absent from the restored hub set become retired, with keys retained.

Volume operations acquire durable engine admission before the shared workspace
mutex, using non-waiting acquisition. Safety capture and retention inherit the
caller's ownership. Busy responses identify the running activity when that
information is available. Restore-as-new also owns its destination name before
persisting the creation intent; creation, rename and prune share that fence.

A backup of a volume that does not exist fails with `volume.not-found`. The check runs
directly before the engine container is created, after the wait for the shared repository. Docker would create the missing volume on mount, and the empty snapshots of a
schedule would then push the good ones out of retention. No retention runs either.

## Runs, restores and backups that stop containers

A restore in place and a backup with "stop containers" need the containers of the volume to
stay down. A run that starts containers would let the application write into half-restored
data or into a running snapshot. Both sides therefore exclude each other on the host that
owns the volume, hub or agent. A plain backup only reads and blocks nothing. A restore into
a new volume stops nobody, but no run may start on that volume before it is complete.

- **Registry:** one list in memory per host process. A run registers the volumes and bind
  mounts of its Compose model and of its existing containers, and those of the restore point
  when it returns to one; exclusive work registers the volume that it writes or reads. Each side checks and registers in one step, so exactly one wins. Bind mounts also
  overlap when one folder contains the other. A crash leaves nothing held. An unconfirmed
  writer counts as exclusive work.
- **Shared containers:** two pieces of exclusive work also exclude each other when one
  container uses both volumes. Otherwise the first one to end would start that container
  under the other. A scheduled backup waits for the other one without a limit.
- **Runs:** start, restart, deploy, redeploy, recreate, image update and image restore of
  stacks and containers register before their first effect. A manual run ends as
  `runtime.volume-busy` without any change. A scheduled update waits up to 15 minutes and is
  then skipped with that code. The notice names the reason. Another update window of the host
  that is due meanwhile queues behind it. Create container and the bulk starts are refused or skip the
  container with `volume.workspace-busy`. Stop and down always work.
- **Exclusive work:** a person who starts a restore or such a backup during a run gets
  `volume.workspace-busy` at once. A scheduled backup waits in the waiting state of its run
  without holding anything. The first attempt after 15 minutes runs, or fails with a history
  row and the normal notice. A retry from the jobs page counts from the first attempt, too.
- **Prune:** manual and scheduled container prune check each container directly before its
  removal. They keep containers of an unfinished run, and containers that an unfinished
  backup or restore stopped or that wait for a new restore after a failed one. Networks of
  such containers stay as well, because Docker counts them as unused while the container is
  stopped. A Compose container without a known stack is checked by its own ID only and
  stays prunable.

Limits: a waiting scheduled update occupies one of the host's activity slots (five by
default), which manual deploys use as well. Auto Heal checks the volumes once before it
restarts a container and does not register; the consumers of a restore are stopped, so it
rarely finds one. The proxy module restarts its own proxy without this check, and so does
anything that starts containers outside Docklet.

## Renaming a volume or a stack

A rename copies each volume to its new name and removes the source afterwards. Before the
first effect it takes the locks of the old and new names and checks again that the source is
unused and the target absent. A running backup, restore, file change or unconfirmed writer
refuses it (`volume.workspace-busy`), and so does a run that can start containers with these
volumes; until the rename ends such runs are refused in turn. It holds the locks until it ends; finishing an
interrupted rename at the next save takes them again.

- **Complete copy:** the copy stream must reach its end-of-archive blocks, and every entry
  of the source must be in it. The daemon skips a file that it cannot read and still ends
  the stream normally, so the tools image lists the source for comparison. Sockets are
  excused. The listing is read from the attached output, because a container log changes names
  that are not valid UTF-8 and may rotate. Otherwise the rename ends with `volume.copy-incomplete`, removes the target and
  keeps the source; the missing names are in the log. File contents are not compared.
- **Schedules and history** move in the transaction that saves the stack row, or in one of
  their own for a single volume. Before the copy, a schedule that a deleted volume left at
  the new name is removed. History at that name stays, and the rename journal records its IDs.
- **Recovery after a crash:** a rename that reached the stack row has moved the rows with it,
  so recovery only removes the sources. For a journal of an older version, which did not move
  them, it moves the rows first. Any other rename goes
  back, and only the rows that it moved go with it. A folder that already had the new name
  is no proof that the stack row was saved.

Limit: a schedule of a bind mount inside the renamed stack folder keeps its old path. Its next
run fails with a notice, and the schedule has to be created again for the new path.
A hub that is killed while the volumes are still being copied goes back to the old name, but
keeps the partial copies under the new name: the journal cannot prove that they belong to the
rename. The same rename is refused with `volume.exists` until these volumes are deleted.

## Restore responsibility

Restore admission returns an activity and restore ID. Its durable phases are
`preparing`, `writing` and `done`. A replace restore records its own consumer IDs
before stopping them, takes a safety snapshot, writes the selected data, and
restarts the still-matching IDs. Consumers are running, restarting and paused
containers; a paused one runs afterwards. An incomplete safety snapshot stops the
restore before the write (`volume.restore.safety-incomplete`), because the write could
destroy files that exist nowhere else; a restore into a new volume needs none. Every outstanding pending restore of the volume
contributes inherited restart responsibility. A failed preparing recovery restarts
only consumers it stopped itself; earlier failed-write responsibilities stay in
their original rows until a later restore succeeds. The overview lists every such
row in `pendingRestores`, so a newer `lastRestore` cannot hide an older obligation.

A failure after writing starts leaves consumers stopped and retains the safety pin.
Restart reconciles interrupted work without replaying a data write. Unconfirmed
old engine or helper removal fences the entire volume, including settlement and
consumer restarts, until a retry confirms the writer is gone. Restored hub database
rows describe historical Docker state: they never authorize container restarts or
new-volume cleanup, and all restored pending responsibilities are cleared.
Restored reconciliation keeps admissions closed until the whole settlement,
including the engine step, succeeds. Failed passes retain restored classification
on admission and timer retries. A routine retry settles interrupted runs only for
the volumes it recovered; queued or running backups of other volumes keep running.
A consumer that cannot be started again after a restart settles its own run as failed with
`volume.backup.restart-failed` and sends the failure notice; the other runs settle normally.
Only an unreachable Docker daemon keeps the settlement open for the next retry. The notice of
an agent needs a connection to its hub at that moment; without one the failure is only in
the history.

Restore-as-new persists its intent before Docker creation and verifies the unique
restore label afterward. Cleanup removes only a volume still carrying that run's
label and only after its writer is confirmed gone. It never deletes a foreign
same-name volume. Failed cleanup remains a durable retry obligation.

## Portable uploads and runtime tools

Compressed sessions are limited to 4 GiB. Admission transfers the consumed file to
an operation-owned input directory, outside upload-session expiry. A complete Go
validation pass checks gzip/tar integrity, relative paths, duplicate normalized
paths, allowed member types, link relationships and at most 200,000 entries.
Symlinks remain data; later entries below a symlink are refused. Hardlinks may
refer only to earlier regular members. The sum of regular-file sizes is capped at
16 GiB (`expanded-too-large`); the serving process does not infer daemon-host free
space. Scratch ENOSPC is `insufficient-space` during preparation, before target
writes. Consumers remain untouched or are restarted after a preparing abort.
Refusals after admission persist the safe reason with the restore row; the overview
returns it as `lastRestore.reason` for clients that follow the activity.

A second pass verifies the input hash while re-encoding only validated headers to
an uncompressed tar stream sent through Docker's archive API into a separately
labelled scratch volume. Container-local input paths are never daemon bind sources.
The existing pinned helper has no `cp`, `df` or `find -exec`: copying uses checked
staging through a temporary tar, and clearing uses shell globs for ordinary and
hidden names. Capacity fields are optional and omitted when unavailable.

The Rustic image is a scratch image without a shell or `stat`. For mount targets,
a tools helper runs `stat -c %d /target /parent` immediately before each Rustic
engine container, using the same private host-bind plan. Equal devices refuse the
operation before repository effects. Same-filesystem bind mounts are unsupported.
There is an accepted window between the helper and engine creates: the host mount
can change in that interval, because Docker resolves each bind at its own create.
A historical passing target test does not replace this per-operation witness.

## Transport and recovery boundaries

Read operations have a 60-second deadline and an 8 MiB JSON/output limit. Browse
is non-recursive and refuses more than 5,000 entries. Other Edge commands keep the
buffered five-minute transport.

Downloads have no byte cap and run in two phases on the owning engine, on the hub, on
Direct hosts and on Edge hosts whose agent and hub both support the
[streamed body](edge-threat-review.md#streamed-snapshot-downloads):

- **Admission** happens before any byte: backup row, snapshot identity, volume operation,
  download activity, repository and password. Every refusal stays a typed `BackupProblem`.
- **Stream:** the engine then answers `200` without `Content-Length` and writes the gzip
  header at once. While the snapshot restores into scratch, an empty gzip sync block
  follows every 10 seconds, so proxies with a first-byte or idle timeout see a live
  response. The helper's uncompressed `tar` of the restored tree is then compressed into
  the same gzip member, with the entry layout of earlier archives.
- **Budgets:** the four-minute preparation budget covers repository and password
  resolution and the restore; when it expires the activity records
  `volume.backup.engine-timeout`. The transfer uses the request lifetime, bounded end to
  end by 30 minutes on Direct and Edge.
- **Failure after the `200`:** a restore, `tar` or copy failure aborts the response. The
  transfer is complete only when `tar` exited with status 0 and the stream, read entry by
  entry with each declared length, reaches its end-of-archive blocks; only zero padding may
  follow them.
  HTTP/1.1 clients get a truncated chunked body, HTTP/2 clients a reset stream. The
  browser marks the download failed and the activity records the reason. The hub's
  Direct and Edge forwarding aborts the same way when the agent's body ends with an error. The end
  of an upstream body stays a normal end for every other forwarded response.
- **Cleanup:** client cancellation and maintenance or owner cancellation stop restore or
  transfer. The helper is confirmed removed before the volume admission is released.
  After an engine restart, startup repair records the download activity as interrupted
  and startup recovery removes the labelled helper and scratch volume; nothing replays
  the download.

When either side of an Edge connection predates streaming, the download keeps the
bounded, fully prepared response: a known snapshot size of at most 512 MiB, the packaged
archive checked again against that cap, and a three-minute preparation budget. The web
interface uses a browser download on every connection, so a refusal appears as a failed
download.

Hub-local workers register with the maintenance drain and settle their durable
state before database replacement can proceed. Hub database archives are
unencrypted. Encrypted target credentials and keys inside them require the
original encryption key; exported recovery keys do not encrypt the archive or
replace that encryption key. Snapshot data without metadata rows is not listed,
and restored metadata for externally forgotten snapshots is unavailable.

The runtime engine is the upstream Rustic v0.12.0 OCI index pinned by digest;
`DOCKLET_BACKUP_ENGINE_IMAGE` may override the complete reference. v0.11.2 could not
restore over existing hard links and reports a backup with unreadable files as complete;
both return with an older override. A repository that v0.12.0 has written can contain an
index form that older versions do not know, so an engine downgrade is unsupported. The index digest
was resolved on 2026-12-27 using the registry manifest response and independently
checked against the SHA-256 of the response bytes. Rustic is
[Apache-2.0 OR MIT](https://github.com/rustic-rs/rustic/blob/v0.12.0/Cargo.toml).
The upstream image is executed as supplied and is not republished by Docklet.

The engine exits with code 3 when it stored a snapshot but could not read every source
file. Docklet records that snapshot, marks the row incomplete and ends the run as
`partial` with `volume.backup.source-unreadable`. The hub or agent log names the files.
Files that disappear during a backup count too, so a busy volume may need "stop containers".
Code 3 without a snapshot, and every other code, is a failure.

Repository passwords reach the engine as files copied into the created container before
it starts. Its environment and arguments are visible to everybody who can read the Docker
API. SMB passwords in volume driver options stay visible there.

The engine reference is overridden only through `DOCKLET_BACKUP_ENGINE_IMAGE`
in this host process's configuration. It is reported read-only by repository
metadata. Writable settings do not select an engine image; adding that path
would require a separate product decision. This keeps engine selection under
the operator's deployment configuration and can be reversed independently of
repository data or the agent protocol.

The external-image licence and digest resolution record is
[`docs/provenance/runtime-images.json`](../provenance/runtime-images.json).

System-managed volume policies are retired at startup before scheduler activation.
Their `system-backup:volumes:*` schedules are cleared and non-terminal runs settle
as failed with the typed `runtime.interrupted` reason. Terminal Francis receipts
remain audit history and age out under existing retention. The application schema
migration cannot delete these records because the scheduler stores them separately;
no scheduler record deletion is required.

Snapshot availability records the last authoritative repository observation. Backup
lists, overview and repository metadata never mount a target or run the engine;
remote filesystem delays therefore cannot turn page views into repository reads.
An explicit snapshot read that reports its snapshot file missing persists an
unavailable observation and its time. Missing paths inside an existing snapshot
are separate. A repository check reconciles every retained row of its destination
from one bounded snapshot inventory, clearing the observation for snapshots seen
again. Execution outcomes remain intact so a later observation can restore their
original meaning. Deleting an unavailable row remains idempotent.

Downloads remain activity-owned through streaming and confirmed helper removal,
so hub maintenance cancels and drains them. Overview exposes the download activity
ID while it owns the volume. Delete remains synchronous and observes request
cancellation; accepted capture, restore and check workers are application-owned.
Streamed preparation has a four-minute budget; buffered Edge preparation has three.
After preparation, streaming follows the request lifetime. Delete permits
four minutes on Edge and thirty minutes on other transports.

Rustic JSON parser fixtures were recorded from the v0.11.2 and v0.12.0 binaries against
synthetic repositories. Only the command field, which includes generator-local
paths, was omitted; the parser tests retain producer shapes and output hashes.
Invalid identities or truncated output are typed failures. Unknown and negative
size observations remain unknown rather than becoming empty successful backups.

An unavailable terminal database write does not release operation admission.
The worker retries terminal persistence while retaining its activity and locks,
so maintenance cannot pass a write whose final state has not committed.

The web reads host overviews for next-run instants, usable targets and running
activity IDs. It preserves custom cron without recomputing host schedules, follows
accepted restores asynchronously and rediscovers lost admissions without repeating
them. Recovery keys are requested only after confirmation and remain in the open
dialog rather than query caches. These mappings retain the server capability gate.
