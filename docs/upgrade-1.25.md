<!--
Source: docklet-next/docs/upgrade.md
Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
Retrieved: 2026-12-28
License: Apache-2.0
Deviations: Original upgrade notes for 1.25.0, kept apart from the general guide because of their length.
-->

# Upgrade to 1.25.0

1.25.0 fixes security, backup and stack defects. Earlier releases are affected: upgrade
soon, and update every agent too: many fixes run on the host itself. The general
steps are in the [upgrade guide](upgrade.md).

## Before you upgrade

- **Copy every database.** Migration 011 (schema 11) runs on the hub and on each
  agent. 1.24.1 refuses a schema 11 database. Create and download a hub archive, and
  with each agent stopped copy the host directory mounted as its `/app/data`. You need
  these copies for [going back](#going-back-to-1241).
- **Order:** hub first, then every agent. The agent contract moves from 35 to 36;
  agents from contract 18 on stay compatible. See [compatibility](compatibility.md).
- **Own Compose file:** the packaged file now forwards `TRUSTED_PROXIES`. Add the line
  if you keep your own file and set that variable.
- **Own backup engine image:** an override in `DOCKLET_BACKUP_ENGINE_IMAGE` with an older
  Rustic keeps the old faults. Remove or update it.

## After the upgrade

1. If a schedule copies Hub archives to a backup target: open **Hub database** (`/hub-backups`) and
   save the new copy key outside the hub. These copies are now encrypted (`.tar.age`);
   without the key nobody can read them.
2. The first new copy replaces the recorded plain copies whose local archive still
   exists. The page lists other plain archives on that target: delete them. Check targets
   that no schedule uses any more by hand: folder `docklet-backups/hub`, files ending in `.tar` or `.tar.partial`.
3. If others could read such a share, rotate agent tokens and stored credentials.
4. Check the backup page after earlier stack renames. A schedule that stayed at the old
   volume name does not move by itself and fails with a notice: delete it and create it again
   at the new name. The same holds for a schedule of a bind mount below a renamed folder.
5. Update all agents. Until then an in-place restore of a volume with hard links still
   fails on that host and leaves the container stopped, its runtime view still returns
   Compose values, and a `docker run` import still uses the old rules, for example
   `--privileged=false` becomes `privileged: true`.

## Going back to 1.24.1

Going back is supported only until the first 1.25.0 backup into a repository. A schedule
makes that backup soon after the upgrade, so decide early, or turn the schedules off
before the upgrade. Changes stored in the Docklet databases after the copies are lost; stack
files, bind mounts and volumes keep their current state.

1. Hub: set the 1.24.1 pins in `HUB_IMAGE` and `DOCKLET_AGENT_IMAGE` and stop the hub. Keep its
   data volume: it also holds the stack files with their relative bind mounts, which running
   stacks still use. Move only the database files aside, because the restore refuses a schema
   11 database. For the packaged installation:

   ```sh
   docker compose -f compose.yaml --env-file .env stop hub
   docker run --rm -v docklet-next_hub-data:/data alpine:3.22.6 sh -c \
     'mkdir /data/before-going-back && mv /data/docklet.* /data/before-going-back/'
   ```

   With a bind mount such as `./data`, move the `docklet.*` files in that directory instead.
2. Restore the hub archive from before the upgrade with the commands in
   [offline hub database recovery](upgrade.md#offline-hub-database-recovery). Ignore the advice
   there about an empty replacement volume: step 1 replaces it. An archive that the page still
   listed is already in the backup volume; its ID is the file name without `.tar`. Keep the
   moved files until everything works.
3. Agents: stop the agent, move its `/app/data` directory aside, put the copy in its place and
   start it with the 1.24.1 image pin.
4. Keep the copy key. After a later upgrade the hub creates a new one, and copies written
   before need the old key.

## Sign-in and access

- Without sign-in (none mode) the hub gives data only under `APP_URL`, IP addresses and
  local names. An own domain or tailnet name works only as `APP_URL`, and a reverse
  proxy has to pass the original `Host` header.
- `PUT /users/{id}` no longer takes a password; use `reset-password`. `/api/docs` is gone,
  `/api/openapi.json` stays.
- `/history/capacity` needs an administrator. A Restricted user can no longer accept an
  unavailable drift check on start.
- An email address that another account uses is refused. Changing the password is
  limited to five attempts per minute.
- A Direct host whose address redirects, for example from http to https, goes offline with
  that reason. Enter the final address.
- The deprecated multipart archive upload to an Edge host is limited to 512 MiB. Chunked
  uploads are not affected.
- One save in a stack or volume folder may hold at most 20 times the configured file
  size, about 200 MiB by default.

## Backup and restore

- The backup engine changes to Rustic 0.12.0 and is pulled on first use. Do not go back to
  an older engine or Docklet version for the same repository after the first backup.
- A backup that could not read every file now ends as incomplete with the reason.
  Before, it counted as complete. Files that disappear during the backup count too; for
  busy volumes use "stop containers".
- A backup of a volume that no longer exists fails with a notice. Before, it created the
  volume empty and stored an empty snapshot.
- While a restore or a backup with stopped containers uses a volume, start, deploy, update
  and recreate with it are refused as busy. A scheduled update waits up to 15 minutes
  and is then skipped. The same holds while a stack rename copies volumes.
- After a restore a container that was paused before runs.
- System prune keeps containers that a run, backup or restore still needs, and the
  backup engine image.
- To restore an encrypted copy offline with `restore-hub`, decrypt it first with `age -d`.
  An older version can neither read nor remove encrypted copies.

## Stacks and containers

- A stack rename now moves the schedules and history of its volumes.
- Stacks in folders of the same name, such as `media/app` and `games/app`, now both
  appear. Without a top-level `name:` they share one Compose project name.
- With two stacks of the same Compose project name, also in different folders, actions run
  only for a stack that owns all containers with that name. If both have some, both are
  refused, although 1.24.1 allowed it. Give one its own name. The volumes stay under the
  old name, so move the data by hand if needed.
- Deleting a stack never removes the projects directory or volumes of another project,
  and stops at the first failure.
- A stack outside the projects directory can be read, started and stopped, but not edited
  or updated.
- A container with a fixed IP address keeps it through update, redeploy and edit.
- Redeploy no longer pulls images with `pull_policy: never` or images that the stack builds
  itself. `daily`, `weekly` and `every_<duration>` are pulled once their time has passed.
- With several credentials for one registry a pull uses one that can read the image.
  Builds use the last enabled entry, as before.
- Builds honour `<Dockerfile>.dockerignore` instead of `.dockerignore`, like `docker build`, and
  apply `network`, `extra_hosts`, `shm_size` and `ulimits` with BuildKit. A build that only worked
  because these were ignored can fail.
- The `docker run` import maps many more flags and names the ones it leaves out. It refuses
  an unknown flag that may take a value, because the value could be taken for the image.

## Runs and pages

- After a kill or power loss hub and agent start at once instead of waiting up to 90
  seconds.
- Open pages show a container that stopped outside Docklet within a few seconds, and a crash
  as failed after the next minute sample, usually within about 70 seconds. A Direct agent
  without a reachable `MANAGER_API_URL` sends no events; its changes appear after a reload.
- The ID of a settled manual job run is known for 90 days. A repeated request with an older
  ID runs again.
