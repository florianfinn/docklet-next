<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/docklet-next-logo-dark.svg">
    <img src="docs/assets/docklet-next-logo-light.svg" alt="Docklet Next" width="420">
  </picture>
</p>

<p align="center">
  <strong>Docker and Compose management for a small number of hosts.</strong><br>
  Go hub and agents · React interface · SQLite · one operator and a few users
</p>

<p align="center">
  <a href="https://github.com/florianfinn/docklet-next/releases/latest"><img alt="Latest release" src="https://img.shields.io/github/v/release/florianfinn/docklet-next?sort=semver&color=7F22FE"></a>
  <a href="https://github.com/florianfinn/docklet-next/actions/workflows/checks.yml"><img alt="Repository checks" src="https://github.com/florianfinn/docklet-next/actions/workflows/checks.yml/badge.svg?branch=main"></a>
  <a href="LICENSE"><img alt="Licence: Apache-2.0 and BSD-3-Clause" src="https://img.shields.io/badge/licence-Apache--2.0%20%2B%20BSD--3--Clause-0092B8"></a>
  <img alt="Platform: linux/amd64" src="https://img.shields.io/badge/platform-linux%2Famd64-555">
</p>

<p align="center">
  <a href="#-auf-deutsch">Deutsch</a> ·
  <a href="#-features">Features</a> ·
  <a href="#-quick-start">Quick start</a> ·
  <a href="#-documentation">Documentation</a> ·
  <a href="#-licence">Licence</a>
</p>

---

## 🇩🇪 Auf Deutsch

Docklet Next verwaltet Docker und Compose auf einer kleinen Zahl von Hosts. Ein
Hub in Go bedient die Weboberfläche und den eigenen Host; weitere Hosts kommen
über Agenten dazu. Gebaut für eine Person, die alles betreibt, und wenige weitere
Nutzer. Die Oberfläche gibt es vollständig auf Deutsch und Englisch.

- 🧱 **Stacks und Container:** Compose-Stacks anlegen, bearbeiten, importieren
  und ausrollen; Stacks und Container starten, stoppen, neu starten und neu
  erstellen; Live-Logs und Shell im Container.
- 🖥️ **Hosts:** der Hub-Host plus Direct-Agents (der Hub verbindet sich) und
  Edge-Agents (der Agent baut den Tunnel auf), mit Installationspaketen und
  Wartung direkt aus der Oberfläche.
- 🔄 **Images und Updates:** Update-Prüfung, Richtlinien und Zeitpläne,
  Mindestalter für neue Images, Wiederherstellungspunkte und
  Schwachstellenscans. „Hub und Agenten aktualisieren“ aktualisiert in einem Schritt erst
  den Hub und dann jeden geeigneten Agenten; übersprungene Hosts werden mit Grund
  genannt.
- 🩺 **Health und Logs:** erklärt, warum ein Container gestoppt ist, liest
  Log-Level aus der Zeile, zeigt Fehlerdichte, gleichzeitige Störungen und
  fasst große Logs zu Mustern zusammen.
- 💾 **Speicher und Netzwerke:** Volumes, Bind-Mounts und Netzwerke,
  verschlüsselte Volume-Backups mit Wiederherstellung und Backups der
  Hub-Datenbank.
- 📊 **Betrieb:** Dashboard mit Verlauf und Service-Widgets, Aktivitätszentrum,
  Benachrichtigungen, Auto Heal, globale Suche (Strg/⌘+K) und Massenaktionen.
- 🔐 **Zugang:** lokale Konten, Anmeldung über einen vertrauenswürdigen
  Reverse-Proxy oder ohne Anmeldung; ein Administrator, einfache Nutzer mit
  wenigen Rechten und API-Schlüssel.
- 🔀 **Optionales Proxy-Modul:** Routen für bestehende Traefik- und
  Caddy-Installationen verwalten.

Installation und weitere Dokumentation folgen unten auf Englisch.

---

## ✨ Features

| | Area | What you get |
| :---: | --- | --- |
| 🧱 | **Stacks and containers** | Create, edit, import and deploy Compose stacks; start, stop and restart stacks and containers and redeploy stacks as durable action runs; edit and recreate standalone containers; live logs and an interactive container shell. |
| 🖥️ | **Hosts** | The local hub host plus Direct agents (the hub connects) and Edge agents (the agent tunnels out), with onboarding packages and host maintenance (edit, check, reconnect, restart, remove). |
| 🔄 | **Images and updates** | Image inventory, update checks, vulnerability scans through the pinned tools image, update policies and schedules, an optional minimum image age, restore points and recovery of interrupted runs. **Update hub and agents** updates the hub first and then every eligible agent in one step. |
| 🩺 | **Health and logs** | A Health tab that explains why a container stopped, log levels read from the line, repeat collapse and an error-density strip, a Disruptions view of containers that failed together and a pattern mode for large logs. |
| 💾 | **Storage and networks** | Volumes, bind mounts, networks, encrypted volume backups and restore, and coordinated hub database backups. |
| 📊 | **Operations** | Dashboard with host history and service widgets, activity center, notifications with named targets, Auto Heal, global search (Ctrl/⌘+K) and bulk actions. |
| 🔐 | **Access** | Local, proxy or no sign-in mode, a global administrator, simple users with a short allowlist of rights, and API keys. |
| 🔀 | **Optional modules** | Proxy route management for existing Traefik and Caddy installations, switched on hub-wide in Settings. |
| 🌐 | **Languages** | English and complete German interface. |

## 📦 Status

**Status: 1.24.1.** A fresh hub opens first-run setup; complete it right after the first start. An upgraded hub keeps its completed setup; see the [upgrade guide](docs/upgrade.md) for older installations. Release images target linux/amd64.
The hub uses SQLite on local persistent storage; no database service or import of
earlier docklet-hub, Arcane or pre-release data is supported.

## 🚀 Quick start

> [!TIP]
> The [release package](docs/install.md) is the supported installation: its
> Compose file pins both images by version and digest and forwards every sign-in
> setting. The example below is for a first look.

This example keeps everything of Docklet in one directory and manages the stacks
next to it:

```text
/srv/docker/            projects directory: one subdirectory per stack
/srv/docker/docklet/    Docklet itself: compose.yaml, .env, data/, backups/
```

Any local directory works: change the lines marked `# change` and the values in
`.env`.

**1. Compose file.** Create `/srv/docker/docklet/compose.yaml`:

```yaml
name: docklet
services:
  hub:
    # "Update Docklet" in the UI sets HUB_IMAGE in .env (in-place update).
    image: ${HUB_IMAGE:-ghcr.io/florianfinn/docklet-next-hub:1.24.1}
    restart: unless-stopped
    stop_grace_period: 30s
    labels:
      io.docklet.system: hub # self-protection: Docklet hides its own stack
    ports:
      - "127.0.0.1:3552:3552" # local reverse proxy; "3552:3552" for direct access
    environment:
      APP_URL: ${APP_URL:?Set APP_URL in .env}
      TRUSTED_PROXIES: ${TRUSTED_PROXIES:-} # address range of your reverse proxy
      ENCRYPTION_KEY: ${ENCRYPTION_KEY:?Set ENCRYPTION_KEY in .env}
      PUID: ${PUID:?Set PUID in .env}
      PGID: ${PGID:?Set PGID in .env}
      TZ: ${TZ:-UTC}
      PROJECTS_DIRECTORY: /srv/docker # change
    volumes:
      - ./data:/app/data
      - ./backups:/var/lib/docklet/backups
      - /srv/docker:/srv/docker # change
      - /var/run/docker.sock:/var/run/docker.sock
```

**2. Settings.** Create `/srv/docker/docklet/.env` beside it:

```dotenv
APP_URL=https://docklet.example.com
PUID=1000
PGID=1000
TZ=Europe/Berlin
```

**3. Start.** Add a new encryption key and start the hub:

```sh
cd /srv/docker/docklet
echo "ENCRYPTION_KEY=$(openssl rand -hex 32)" >> .env
chmod 600 .env
docker compose up -d
docker compose logs hub
```

<details>
<summary><strong>⚙️ Variables used by the quick start</strong></summary>

| Variable | Required | Meaning |
| --- | --- | --- |
| `APP_URL` | yes | Public origin of the hub, the root of a dedicated domain or subdomain. Links, sign-in and agent connections use it. |
| `ENCRYPTION_KEY` | yes | Encrypts stored credentials (registry logins, backup targets and their keys) and secures sign-in sessions. Keep a copy with your backups: without the original key a restored hub cannot read those credentials, and changing it later makes them unreadable. |
| `PUID`, `PGID` | yes | User and group the hub runs as. Use the owner of the projects directory (`stat -c '%u %g' /srv/docker`), so Docklet can create and edit stacks there. The hub hands `data/` and `backups/` to this user at startup. |
| `HUB_IMAGE` | no | Set by the in-app update; leave it out of `.env` at first. |
| `TRUSTED_PROXIES` | behind a proxy | Address range of your reverse proxy as the hub sees it, for example `192.0.2.10/32`. Without it all visitors share one sign-in limit and session cookies lack the `Secure` attribute. |
| `TZ` | no | IANA time zone for schedules and dates, default `UTC`. |
| `PROJECTS_DIRECTORY` | no | Where stacks live inside the container. Mount it at the same path as on the host, as above, so relative paths in your stacks resolve correctly. |
| `DATABASE_URL`, `DOCKLET_BACKUP_DIR`, `DOCKER_CONFIG` | no | Database file, hub backup archives and registry login data. The image already points them into the mounted `/app/data` and `/var/lib/docklet/backups`; the volume mounts are enough. Set them only to move these files. Exception: with `PUID=0` and `PGID=0`, add `DOCKER_CONFIG: /app/data/.docker` under `environment`. |

All other settings, such as proxy sign-in or image overrides, are
described in [`.env.example`](.env.example). Docklet keeps its own settings in the
database under `data/`; there is no separate configuration directory. Keep `data/`
on a local disk, not on a network share.

</details>

**4. Reverse proxy.** Serve the hub through a TLS reverse proxy that forwards
WebSockets to `127.0.0.1:3552` (see the
[reverse-proxy guide](docs/deployment/reverse-proxy.md)). Without a proxy on this
host, publish `3552:3552` and set `APP_URL` to the address you open in the browser.

**5. First-run setup.**

> [!IMPORTANT]
> Open the hub and complete setup right away, before others can reach it:
> choose how to sign in (local accounts, a trusted reverse proxy, or no sign-in)
> and create your administrator account.

Docklet hides its own directory and containers, as described at the label above.
Then use **Hosts** › **Add host**; the hub generates the agent installation
package. Before production use, switch to the release package for digest pins,
proxy sign-in and the documented upgrade path.

## 📚 Documentation

Use the [installation guide](docs/install.md) with a package from
[GitHub Releases](https://github.com/florianfinn/docklet-next/releases), then add
agents through the hub.

| Guide | Read it when |
| --- | --- |
| 📥 [Installation](docs/install.md) | installing the release package, choosing sign-in and adding agents |
| ⬆️ [Upgrading and recovery](docs/upgrade.md) | before changing versions or recovering a failed update |
| 🔗 [Compatibility](docs/compatibility.md) | mixing hub and agent versions |
| 🌍 [Reverse proxy](docs/deployment/reverse-proxy.md) | serving the hub at the required dedicated domain or subdomain root |
| 🛠️ [Source build](deploy/hub/README.md) | building local images as a registry-free fallback |
| 🏷️ [Release packages](docs/release.md) | checking how packages are built and verified |

## ⚖️ Licence

Based on Arcane. The core was adopted once and is maintained independently. Own
code is licensed under [Apache-2.0](LICENSE); Arcane-derived parts retain
[BSD-3-Clause](LICENSES/BSD-3-Clause-Arcane.txt). See [NOTICE](NOTICE) and
[licensing](docs/design/licensing.md) for the split and distribution duties.

## 🤝 Contributing and security

Start with [CONTRIBUTING.md](CONTRIBUTING.md), the binding [AGENTS.md](AGENTS.md)
and the [design index](docs/design/README.md); acceptance records are in the
[history index](docs/history/README.md). Current work belongs in
[GitHub issues](https://github.com/florianfinn/docklet-next/issues) and
[milestones](https://github.com/florianfinn/docklet-next/milestones). Report
vulnerabilities privately as described in [SECURITY.md](SECURITY.md).

For agent collaboration, follow [Agent coordination](AGENTS.md#agent-coordination)
and [Branches, review and completion](AGENTS.md#branches-review-and-completion).
The separately maintained
[subagent-orchestration skill](https://github.com/florianfinn/claude-skills/tree/master/plugins/subagent-orchestration)
is an optional general reference; project instructions take precedence.
