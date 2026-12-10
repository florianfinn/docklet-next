<!--
Source: docklet-next/issues/803, docklet-next/issues/724
Revision: 8ae3c7ebff23ff3a66ff61ced6190b4097ed438b
Retrieved: 2026-12-09
License: Apache-2.0
Deviations: Original design for M57 (#803, #724 item 4).
-->

# Install fence for stack update checks

Design for M57 (#803, #724 item 4) on agent contract 31. It folds the
independent design review (blockers B1–B3). No wire change, no migration.

## Problem

A stack update check (`CheckProjectUpdates`) observes each service's running
image and then replaced all stored rows of the stack with a blind delete and
insert. A check that observed image A before a verified stack update installed
B, and saved after the update acknowledged its rows (#801), restored the A→B
preview: the stack list offered the installed update again until the next
check. Every other writer of these rows already used a compare-and-swap
condition.

## Decision

A stack check takes an **install fence**, the project's monotonic install
counter, before its first Docker read. Every verified image lifecycle of the
stack (update, rebuild and restore) records an **install stamp** per selected
service: the next counter value and the store-native key of the image the
service runs after the deploy. Non-restore runs then acknowledge the stored
checks as before; restore runs only stamp.

The save drops the new row of a service when that service has a stamp newer
than the fence and the row did not observe the stamped key. The stored row of
that service stays. Rows of other services, of services without a newer stamp,
and rows that observed the stamped key save as before. The check answers with
the stored rows of its services, so a fenced service reports the stored state.

Stamps and saves serialise on one lock per project in `ImageUpdateService`.
The lock covers SQLite work only, never Docker, registry or preflight work.
Stamps live in memory: a check cannot outlive its process, and every process
(hub, Direct agent, Edge agent) builds exactly one `ImageUpdateService` that
runs both its checks and its lifecycle acknowledgements.

Rejected:

- Ordering by check start time on every row: depends on wall clock across
  checks and accepts a stale A→C row.
- Resolving the tag again in the save transaction: version updates change the
  tag, a containerd index can hold several manifests for one platform, and it
  needs Docker I/O inside the SQLite transaction.
- A stored-row comparison (`current == new latest` plus check time): accepts a
  stale A→C row.
- One project-wide stamp replaced per install: forgets an earlier install of
  another service.
- A persisted generation column: a migration without benefit for checks in
  flight.

## Contract (internal)

`backend/internal/imageupdate`:

- `ProjectInstallFence(projectID) InstallFence` — taken by
  `CheckProjectUpdates` before `beginLocalImageCheck`.
- `MarkProjectServicesInstalled(ctx, projectID, running, installed)` — stamps
  `running` (every present selection) and acknowledges `installed`
  (non-restore selections) under the project lock.
- `SaveProjectChecks(ctx, projectID, fence, records)` — replaces the blind
  save and returns the stored rows of the records' services. Rows of services
  no longer in the model are deleted as before.

## State and rules

- State per project: a counter and, per service, the generation and key of
  its latest stamp. A stamp touches only its selected services.
- A failed or cancelled acknowledgement transaction keeps the stamp: the stamp
  states what runs, not what was acknowledged. A later check that observes the
  stamped image saves normally.
- Fence rule for a service with a newer stamp: the row is kept only if its
  platform marker decodes and its current key equals the stamped key, chosen
  like the acknowledgement chooses it (image ID on the classic store, platform
  manifest digest on containerd). Rows with an error or a legacy marker are
  dropped. Without a stored row the service has no row until the next check.
- Restore: the restored image is stamped, so a check that began before an
  update and observed the restored image keeps its candidate.
- The lifecycle preflight check saves before its run stamps; it is not fenced.
- Equal generations are not newer: a check that began after the stamp saves.

## Failed image observations (K-6, #724 item 4)

An image-level observation that fails invalidates only rows whose own result
is not newer than the failed observation's start; ties count as older. The
rule holds on every write of the failure chain: the no-local-identity
invalidation of rows for the repository and tag, the policy cleanup of digest
consumers, their invalidation, and each consumer's failed save (conditional
inside one transaction). A newer own container result stays actionable; an older one
still loses its candidate.

## Break map

| # | Case | Decision | Test | Red mutation |
|---|---|---|---|---|
| 1 | check saw A, update installs B and acknowledges, check saves | stored row kept | `TestProjectCheckInstallFenceStores` (registry-backed A→B observation, stamp after the local identity reads, classic and containerd index), `TestLifecycleStaleCheckSavedAfterVerifiedUpdate`, `TestCheckProjectUpdatesFencesInstallDuringObservation`, `TestSaveProjectChecksKeepsInstalledRowAgainstStaleCheck` | ignore the fence; acknowledgement without stamp; fence taken after observing |
| 2 | older check saves after a newer one | newer row kept | `TestSaveProjectChecksOverlappingChecksKeepNewer` | ignore the fence |
| 3 | stale check saw A→C | dropped | `TestSaveProjectChecksKeepsInstalledRowAgainstStaleCheck` | compare the candidate only |
| 4 | one check spans installs of x and then y | both kept | `TestSaveProjectChecksPerServiceStamps` | replace the service map per stamp |
| 5 | check starts after x's install, before y's | x saved, y kept | same | promote every service generation |
| 6 | version update changed the tag | key comparison only | `TestSaveProjectChecksKeyRules` | — (tag is not read) |
| 7 | containerd store | manifest digest, never the index ID | same | use the image ID on containerd |
| 8 | error or legacy row with a newer stamp | dropped | same | treat a missing observation as observed |
| 9 | stamp and save interleave | decision under the project lock | `TestSaveProjectChecksDecidesUnderProjectLock` (race detector) | decide before taking the lock |
| 10 | answer of a fenced check | stored rows | updater and unit tests | answer with the new records |
| 11 | check after the stamp | saved | `TestSaveProjectChecksAfterInstallSavesNormally` | fence on equal generations |
| 12 | check, update, verified restore, late saves | a row that observed the restored image is kept, one that observed the update's image is fenced | `TestLifecycleRestoreStampsRunningImage` (real restore run), `TestSaveProjectChecksRestoreStampKeepsMatchingObservation` | restore without stamp |
| 13 | acknowledgement transaction fails or is cancelled | stamp stays | `TestMarkProjectServicesInstalledStampSurvivesFailedAcknowledgement`, `TestMarkProjectServicesInstalledCancelledAcknowledgementKeepsStamp` | roll the stamp back |
| 14 | service removed from the model and added again | its row leaves the store; a later check saves it again | `TestSaveProjectChecksDropsRemovedServices` | — |
| 15 | failed image observation, newer and older own results (also under another policy key, and stack rows of the same reference) | newer kept, older invalidated | `TestFailedImageObservationKeepsNewerOwnResults` | drop the condition on each of the four writes |
| 16 | one image update service per process (hub, Direct, Edge) | single Fx provider; checks and acknowledgements share stamps | `TestImageUpdateServiceHasOneProductionConstructor` (structural), `TestLifecycleStaleCheckSavedAfterVerifiedUpdate` | acknowledge on a second instance |
| 17 | fresh process | no stamps, saves normally | `TestSaveProjectChecksAfterInstallSavesNormally` | — |
| 18 | connected: real registry-backed check captures A and is held at its candidate lookup; a real verified update installs B; late save; fresh check | answer and stored row show no update; the fresh check reports current | `TestConnectedStackCheckAfterVerifiedUpdate` (classic and containerd stores; the update is prepared through `PrepareImageLifecycle`, whose preflight runs the same real check) | ignore the fence; stamp without the manifest digest |
| 19 | pull acknowledgement through the public entry after an acknowledgement: installed image, moved tag, legacy row of the same reference | acknowledged row unchanged | `TestPullAcknowledgementKeepsAcknowledgedStackRow` | drop the candidate match |
| 20 | pull acknowledgement whose row changed while Docker was read (check time only) | row kept as written | `TestPullAcknowledgementKeepsRowChangedDuringRead` | drop the check time from the compare |
| 21 | no-local-identity failure started before or after an acknowledgement | before: kept; after: candidate cleared, never an update | `TestFailedImageObservationAgainstAcknowledgedStackRow` | drop the time condition |
| 22 | version update changed the tag | the acknowledgement stores the deployed definition's policy key; the stack reads current without a check | `TestLifecycleVersionUpdateAcknowledgesNewPolicyKey`, `TestLifecycleDigestUpdateKeepsPolicyKey` | keep the old key |
| 23 | restore after a version update | stamps only; key and candidate kept | `TestLifecycleRestoreKeepsPolicyKey` | write the key on restore |

The numbering above is the reference for the break map (#824).

## Other writers

Besides the fenced save and the acknowledgement, three writers touch stack
rows. A pull acknowledgement writes a row only when the pulled local image is
the row's candidate and the row is unchanged since it was read; an
acknowledged row has a native observation, so its pulls never take the legacy
fallback. A failed image observation without a local identity invalidates
only rows that are not newer than its start (K-6).

## Limits

- Direct and Edge agents run the same in-process code; the transports carry
  only the check request and the lifecycle envelope. Parity evidence is the
  single-constructor guard, the second-instance mutation and the practical
  acceptance cell on both agent kinds.
- The lifecycle preflight check saves before its own run stamps, so its
  fence never drops its rows (rule of row 11).

- A check that began before an update, observed the newly installed image and
  saves after a later restore is dropped; the stored row stays until the next
  check.
- Plain deploy and redeploy runs do not stamp; #803 concerns verified image
  lifecycles.
- The connected containerd case uses a single-platform image, whose local ID
  is its manifest digest; an index whose ID differs from the platform manifest
  is covered by the registry-backed observation test and the unit rows.
