# Design decisions

These documents describe the agreed architecture and governance, not work status.
GitHub issues and milestones hold implementation and acceptance evidence.

| Document | Decision or procedure |
| --- | --- |
| [Arcane revision and module map](arcane-adoption.md) | Selected revision, local module identities and reproducible Go licence inventory |
| [SQLite licence assessment](sqlite-license-assessment.md) | Exact compiled header grants, selected Go/web evidence and packaging boundaries |
| [SQLite hub database](sqlite-database.md) | Driver, files, transactions, fresh schema, Francis, acceptance and the single implementation step |
| [Runtime history](runtime-history.md) | M17 decision: minute sampling, four conditions, stop intents, downsampled history, capacity trend and sustained-load alerts |
| [Service widgets](service-widgets.md) | M17 decision: hub-side Plex, Overseerr and Minecraft widgets, encrypted credentials, certificate pins, egress limits and app links |
| [Personal preferences](preferences.md) | M17 decision: preference sections on the user profile, web synchronisation and the one-time browser migration |
| [Bind mounts](bind-mounts.md) | M16 decision: bind keys, shared path rules, file browser and backups for directory and single-file binds, size scans |
| [Backup completion](backup-completion.md) | M16 decision: hub archive copies to targets, draft target test, per-host delivery state, registration revision, backups overview |
| [Volume backups and recovery](volume-backups.md) | Owning-host lifecycle, immutable targets, recovery keys, observed availability, archive validation and transport limits |
| [Identity](identity.md) | Sign-in modes, direct-peer proxy trust, session boundaries and recovery |
| [First-run setup](first-run-setup.md) | M29 decision (M30: without setup code): first administrator claim, stored sign-in policy with AUTH_MODE override, runtime mode change and lockout guard |
| [Guided tour](guided-tour.md) | #640 decision: optional tour after first-run setup that points at the navigation instead of changing pages, without stored state |
| [Hub update experience](hub-update-experience.md) | M30 decision: hub update view and its terminal decision, navigation hint, gate screens, brand logo colours, local hub addresses with candidate origins |
| [acfs re-adoption](acfs-readoption.md) | M50 decision: acfs v0.10.4 with the adopted Kit, callers on `Root`, strict chmod failures, kept `acfs/atomic` and the offline helper build |
| [Core adoption](core-adoption.md) | One-time Go adoption, scope boundaries, evaluation gates and the dated decision ledger |
| [API contract and UI mapping](api-contract.md) | Reproducible OpenAPI export, generated types and owned DTO/UI gaps |
| [HTTP adapter, live channel and capabilities](adapter-live-capabilities.md) | M3 adapter outcomes, server capabilities, run/event refresh and contract matrix |
| [Activity discovery and bounded recovery](activity-discovery.md) | List projection, lazy detail demand, recovery state table and behavioural guards for #225 and #223 |
| [Run gate and single-hub operation](run-gate.md) | Activity states, gated admission, cancellation, restart recovery and one hub per database |
| [Runtime control and log lifecycle](runtime-control.md) | Opaque-key retries, bounded outcome evidence and unknown recovery, logs/session closure and staged v4 foundation activation |
| [Independent stacks and recorded env files](stack-env-and-peers.md) | Unreadable or duplicate stacks never block other stacks; env files recorded by Compose |
| [Per-row inventory isolation](inventory-row-isolation.md) | M38 decision: build-only services, one unreadable row never empties a host, visible unreadable counts |
| [Simpler everyday use](everyday-use.md) | Truthful update and run feedback, fewer confirmations, readable phone lists (M35) |
| [In-app updates](app-updates.md) | Narrow Compose helper, correlated hub/agent operations, frozen recovery contract and manual failure recovery |
| [Update everything](update-everything.md) | M46 decision: durable hub-then-agents plan, gate on healthy hub settlement, at-most-once agent dispatch, skip reasons and result table |
| [Update version badges](update-version-badges.md) | M40 decision: one shared self-update check for Settings and host cards, identity-owned cache, check-version authority, compact panel |
| [Images and updates](images-updates.md) | Host image guards, safe registry credentials, update policies, scheduled apply, restore points and lifecycle prerequisites |
| [Image pulls](image-pulls.md) | Pull policies of a stack, several credentials for one registry, rate limits |
| [Local images: rebuild hints and update coverage](local-image-rebuild-hints.md) | Rebuild advice for local images with fixable findings, registry provenance on the containerd store, manual check results and runtime-only stacks in the Updates view (M52) |
| [Image drift and Rebuild and deploy](image-drift-and-rebuild.md) | Running images from variables Docklet cannot resolve, drift confirmation bound to the shown references, and the build deploy policy for Rebuild and deploy (M56, contract 31) |
| [Install fence for stack update checks](update-check-install-fence.md) | Stack checks observed before a verified image lifecycle never replace its stamped rows; failed image observations keep newer own results (M57) |
| [Image identity and initial update reads](images-updates-identity.md) | Classic/containerd identity, initial policy/schedule/baseline DTOs, producer fixtures and candidate regression proofs |
| [Observed updates and recovery](scheduled-update-recovery.md) | Two-minute observation, opt-in manual checks, container/stack recovery, outcomes, limits and failed-candidate suppression |
| [Stack updates UI contract](updates-ui.md) | Production update/restore dialogs, policy and notification states, contract gaps and behavioural proofs |
| [Hub-owned stack update policies](update-policies.md) | Policy trigger state table, scheduler authority, frozen runtime admission and durable candidate notifications |
| [Image cleanup progress and compact report](image-prune-progress.md) | Per-image `image_prune` activity counts, run binding without clock comparison, collapsed names and incomplete host results |
| [Update-check progress and results](update-check-progress.md) | Persisted check plans, derived bulk counts, named target results, missing local images and the waiting-phase witness |
| [Update policy model](update-policy-model.md) | M18 decision: check-only default for stacks and containers, global interval, install windows, migration 018, pruning and agent v14 |
| [Schedule rule and hub time zone](schedule-rule.md) | M18 decision: one wall-clock rule with spring gap and autumn fold, selectable hub zone and manual scans |
| [Restore points before deploy](deploy-restore-points.md) | M18 decision: points before deploy and redeploy, durable point evidence, recovery offer and startup cleanup |
| [Container and single service updates](container-service-updates.md) | M18 decision: standalone container update by recreate, previous-image restore and single-service updates |
| [Wire codes in the web catalogue](wire-code-catalogue.md) | M19 decision: total compiler-checked maps from contract enums to EN/DE catalogue keys and the closed completeness criterion |
| [Image versions and variable-bound updates](image-versions-and-variable-updates.md) | M60 decision: default version detection for stable SemVer tags, version policy boundary, manual hint and opt-in `.env` rewrite for variable-bound images, drift guard exemption rule (contract 32) |
| [Calm UI](calm-ui.md) | M61 rules for readable screens (one place per fact, explanation on demand, red only for failures, small empty states, two plus "+N"), info triggers, approval line, run status block, dashboard runtime failures, container update-state join |
| [Everyday polish](everyday-polish.md) | M62 rules: deep link after local sign-in, every displayed time in the hub zone, honest disruption participants, settled health deep links, short refusal headlines, orphan Compose ring group, fit-view remeasure |
| [Update and deploy clarity](update-deploy-clarity.md) | M63 rules: per-service check progress in the update dialog, per-service pin download rows, named self-update layout refusal, YAML anchors outside the edit path, stack-root project-name hint, update-everything recovery and agent lookup retry, minimum-age causes |
| [Warn instead of block](warn-instead-of-block.md) | M64 rules: confirmable warnings for unreadable drift, unresolved Compose parents, host removal with unsettled runs and agent restart with unknown backup state; honest unreadable-file reasons; direct env-write switch on a revision-checked label edit |
| [Stack root layout](stack-root-layout.md) | M59 decision: a stack root's `.env` may select a Compose file in a subfolder; root env, base-file project directory, discovery and restore rules |
| [Stack import](stack-import.md) | M19 decision: one-time GitHub and Docker Hub import, content-only proposal pass, egress limits, mirror address and dialog fences |
| [Bulk actions](bulk-actions.md) | M19 decision: client-side fan-out over single commands, per-action capability, admission outcomes and bulk update eligibility |
| [Notification targets](notification-targets.md) | M19 decision: named targets per channel, migration 019, link base rule, readable notices and the vulnerability notice repair |
| [Unhealthy notice and Auto Heal cooldown](unhealthy-cooldown.md) | M19 decision: persisted condition state, 10-minute minimum duration and hourly quiet period, cooldown, validity hint and agent v15 |
| [Activity retention](activity-retention.md) | M19 decision: configurable hub-wide event and run limits, agent sync and event list order |
| [Global search](global-search.md) | M19 decision: Ctrl/⌘+K palette, rights-bound destinations and quick actions, removal of the Arcane settings search |
| [Network management](network-management.md) | Host-side validation, protected deletion, Direct/Edge writes and agent v6 |
| [Storage and file workspace](storage-workspace.md) | Stateless prune selection and re-checks, helper image policy, workspace mapping and agent compatibility |
| [Stack authoring and deployment](stack-authoring.md) | M7 create/save/label/deploy mapping, non-idempotent create, partial state and hub docker run conversion |
| [Database baseline](database-baseline.md) | SQLite baseline contract, forward-only policy and historical integrity reference |
| [Vulnerability scanning](vulnerability-scanning.md) | Local Docker scanner authority, host admission, retained findings, run evidence and agent v8 |
| [Notification delivery](notifications.md) | Hub-owned delivery, credential boundaries, host ingress and availability |
| [Auto Heal](auto-heal.md) | Per-host settings, ownership, durable restart attempts and silent recovery |
| [Container and host operations](container-host-operations.md) | M14 shared foundation: migration 014, agent contract v11 and ownership |
| [Simple users](simple-users.md) | M15 decision: administrators, users with two levels per assigned stack, login modes, personal keys, sign-out |
| [Resource rights](resource-rights.md) | M15 foundation: rule table, decision points, stack/container resolution, stream revocation |
| [Container shell](container-shell.md) | Pre-upgrade hub acceptance, shell choice, frame protocol, close reasons and session release |
| [Container origin, recreate and edit](container-origin-recreate.md) | Unraid and manual origin, overlay, guards, idempotent recreate and journal recovery |
| [Stack stop mode and service restart](stack-stop-service.md) | Hub stop-mode setting, stopped stacks from the resolved model and single service restart |
| [Host maintenance](host-maintenance.md) | Host edit, fenced agent restart, components, Settings › Hosts and read-only installation files |
| [Host availability](host-availability.md) | Heartbeat liveness, standby and typed agent refusals |
| [Agent surface](agent-surface.md) | Agent and Edge agent module allowlist and host exposure |
| [Edge threat review](edge-threat-review.md) | Assets, attacker positions and verdicts for the adopted Edge tunnel and agent mode |
| [Request limits](request-limits.md) | Size, rate and redirect limits for tunnel peers, events, uploads and agent requests |
| [Host onboarding](host-onboarding.md) | Direct and Edge registration, token lifecycle, installer directories and permissions, hidden agent and stale hosts |
| [Functional cut](functional-cut.md) | M1 module decisions and the R5 evaluation |
| [Frontend consolidation](frontend-consolidation.md) | Frozen React reference and product/demo boundary |
| [Language](language.md) | English repository and UI base, complete German |
| [Free shadcn](free-shadcn.md) | Free component source only |
| [Review workflow](review-workflow.md) | Independent review, findings and merge gates |
| [Publication policy](publication-policy.md) | Public data checks and local denylist |
| [Provenance](provenance.md) | Source headers, inventories, size ratchet and assets |
| [Licensing](licensing.md) | Six adoption and distribution duties |
| [Tools helper image](tools-image.md) | Pinned two-platform helper, offline acfs, gated publication and corresponding BusyBox source |
| [Hub database backup](hub-backup.md) | Coordinated SQLite archives, paired restore and interruption recovery |
| [Request hygiene](request-hygiene.md) | M23 session hint, hub maintenance hold, maintenance outcome for every reader and unavailable-host skips |
| [Dashboard load](dashboard-load.md) | M23 bounded events window, active vulnerability counts, inventory scope retention, metrics lifetime and readiness markers |
| [Capacity, run gate and density](capacity-gate.md) | M23 single disk source and time axis, run gate confirmation read and supported containers per host |
| [Practical acceptance](practical-acceptance.md) | Approved sandbox procedure |
| [Proxy UI concept](proxy-ui-concept.md) | Development-only Traefik/Caddy UI, live lab bridge and three routing-map placements |
| [Proxy UI adoption](proxy-ui-adoption.md) | Prototype presentation on the real proxy model with suggestions and tooltips |
| [Proxy import analysis](proxy-import-analysis.md) | Dated read-only findings from a real Traefik edge and their constraints on the proxy module |
| [Optional modules](optional-modules.md) | M27 design: in-image modules on the feature registry, access-then-gate refusal, admission fence, setup step and host compatibility |
| [Proxy module](proxy-module.md) | M27 design: agent-owned Traefik and Caddy writes, journaled write protocol with recovery and release, verification evidence and measured baseline |
| [Proxy file metadata](proxy-file-metadata.md) | M44 design: replacements keep or report extended attributes and extra links, metadata-loss acknowledgement (contract 25), resolver files |
| [Log and health insights](log-health-insights.md) | M47 design: log level from the line, bounded log reads, Health facts, repeat collapse and density strip, host container history and Disruptions page, browser pattern mode |
| [Stop acknowledgements](stop-acknowledgement.md) | M48 design: stop acknowledgements bound to the Docker start generation, candidate-set cleanup, Stop offers for failed stacks and containers |
| [Deploy progress and raw output display](deploy-progress-display.md) | M48 design: build column from the producer's plan, one-row raw output lines |
| [Deploy run diagnostics](deploy-run-diagnostics.md) | M54 design: confirmed container absence, image outcome per service, failed service and health reason, continuing without the final health wait |

Historical plans belong in the [history index](../history/README.md).
