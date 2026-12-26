# Calm UI: readability and run status (M61)

Status: M61 design (#864; #858–#863). Base: main 126684e475e356d474a2e0e6f67c97babc0a3ea7. Accepted
maintainer decisions: per-variable approval as a switch; keep the update version colour scale, a failed
check no longer colours the count; confirm only Pull & Redeploy, the all-hosts check gets visible
feedback; #862 belongs to M61. Plan and acceptance matrix approved at the M61 kickoff (2026-12-14), with: a failed run's
output collapses only behind a mapped reason; the update dialog shows strategies read-only with a link
to the Compose editor.

## Goal and rules

The hub reads simple and calm without losing features. Five rules apply to every screen this
milestone touches and to later work on them:

1. **One place per fact.** A fact (a count, a state, a hint) is shown in one place; elsewhere at most
   a count with a link to that place.
2. **State as a badge, explanation on demand.** Permanent explanatory sentences move behind an info
   trigger next to the element they explain. Text an operator needs to act or to know which data is
   shown (host scope, refusal reasons, failure messages) stays visible.
3. **Red only for failures.** Available updates, unknown or unchecked states are never red. Colours
   come only from existing tokens (`data-tone` ok, warn, err, cyan, orange, gray, run; `--primary-text`,
   `--cyan`, `--info`, `--muted-foreground`); no new colour values.
4. **Empty things are small.** An empty or unconfigured widget, card or list takes one row with its
   action (scan, set up, open).
5. **Long lists show two entries plus "+N".** The full list is reachable through the "+N" trigger or
   the detail view.

**Nothing removed.** Every action, state, diagnostic and route that exists on main stays reachable
with at most one extra click, by keyboard and on touch. Distinct states stay distinct (for example
backup unavailable vs failed vs absent, scanning disabled vs never scanned vs query error vs partial
hosts, update check unknown vs failed vs current). Shared components change only through explicit
opt-ins, so pages outside this milestone (user dashboard, user shell, Images, Volumes, Backups,
Settings) render as before unless this note names them.

### Info triggers

- `InfoHint` (new, `web/src/shared/components/info-hint.tsx`): an accessible "?" button with a
  localized name that opens a tooltip on hover, focus, click or tap and closes on Escape. It always
  renders, independent of the help preference, because it carries text that used to be on screen.
- `HelpTooltip` stays the trigger for optional extended help and keeps honouring the Off preference.
- `PageHeader` gets an opt-in `info` mode: the description renders as an `InfoHint` next to the title.
  Host scope text (`{scope}` on Stacks and Containers) stays visible as plain text.

### Lists

- `TruncatedList` (new, shared): the first two items and a "+N" button (focusable, tappable, Escape
  closes) that opens a popover listing every item; its accessible name states the hidden count. The
  list is bounded by the space Radix reports and takes focus on open, so long lists scroll by
  keyboard, wheel and touch on a phone.
- An unknown or not-checked update state on a stopped stack renders as a quiet dash that keeps the
  existing interactive check-details trigger (`update-indicator.tsx`).

## Step plan

| Step | Issues | Light | Owner | Done when |
|---|---|---|---|---|
| S0 shared primitives + this note | #864 | green | main thread | InfoHint, TruncatedList, PageHeader info mode with tests; no caller changed yet |
| S1 stack page | #858 | yellow | worker | approval line with switches, pending-only badge tone, calmer cards; break map B1 green with red proofs |
| S2 run view and action center | #859 | yellow | worker | status block with per-container rows and travelling bar; action center lines, topic colours, fleet grouping, check counts; break map B2 |
| S3 dashboard | #860 | yellow | main thread | runtime failures in headline and Problems; single counts; compact empty widgets; break map B3 |
| S4 lists and secondary pages | #861 | green | worker | ports "+N", quiet dash, origin text, aligned host blocks, security empty state, hosts technical details, update dialog table, subtitles; rows B4 |
| S5 container update state | #862 | yellow | main thread | Compose rows show the stack service state under the join rule; break map B5 green with red proofs |
| S6 redeploy confirmation | #863 | green → yellow (async admission) | main thread | Pull & Redeploy confirms with a pre-send recheck; all-hosts check announces its admitted run; rows B6 |

S0 is the first commit range on the milestone branch; every later step starts from a head that
contains it. Worker steps S2 and S4 start after S0 (at most two workers at a time); S1 starts when S4
is integrated, because both touch `web/src/shared/components/updates` and `web/src/shared/messages`.
S3, S5 and S6 are main-thread steps. No API, schema, migration or wire change in this milestone; a step
that finds it needs one stops and records a dependency gap.

---

## S1 Stack page (#858)

### Decision
- **Approval line.** `StackBindingNotice` is replaced by one header line "N updates need your approval
  · VAR_A · VAR_B" (variable chips through TruncatedList). It appears only while at least one service
  with a pending update is refused because of a variable binding. Expanding it shows one row per
  approval group with variable, file, the target value (derived as today in `binding-text.ts` from the
  pending update), affected services (TruncatedList) and a switch "Docklet may set this variable".
- **Groups.** Members are all eligibility rows refused for a variable binding, grouped by variable,
  path and shape; a group appears while at least one member has a pending update. The row set itself is
  the membership; `sharedWith` is only a capped preview and never used for membership. The backend
  writes a shared variable only for all its users (`lifecycle_env.go`), so a group is a conflict row
  (switch disabled, services and reason visible) when its members would need different target values,
  a member has no pending target or is in drift, or a `sharedWith` preview names a service outside the
  rows. "N updates need your approval" counts the members with a pending update.
- **Switch.** There is no revision-checked Compose save (M60 AUTO-3), so the switch never writes in
  the background. Turning it on builds the label edit for every member in memory with the existing
  single-service splice (`env-write-label.ts`); only when every edit succeeds it hands one proposal
  (stack id, exact base text, new text) to the Compose editor as an unsaved draft. If any member's
  layout is unsupported, nothing is handed off and the row shows the snippet for every member. An
  existing editor draft is kept as today. After the operator saves, the members are eligible and the
  group leaves the approval line (approved services no longer need approval).
- **Allowed services and other states.** Services that already carry the label appear in the expanded
  list as quiet rows "Docklet may set its variable" with an off switch that proposes removing the label
  for that service (the M60 single-service path). Locally built services, current variable-bound
  services, project-level refusals, external or unsupported bindings and drift keep their explanation
  as a quiet row (or the existing project refusal line); the Pull & Redeploy guidance for same-tag
  rebuilds stays in its row. The M60 service-detail Allow/Disallow route and the build/redeploy action
  stay unchanged, also when the header has no approval group.
- **Badge tone.** The stack header and stack list count badge colour comes from the highest pending
  update kind only (existing version scale). A failed check never colours the count; it keeps its own
  marker in the service row and in the check-details hover. Other `UPDATE_TONE` consumers (images,
  update radar, single-container chips) are unchanged.
- **Update card.** The detail-page variant of `StackUpdatePanel` (opt-in prop) drops the alarm header
  and the repeated hint paragraph; the manual-install and restore sentence moves behind an InfoHint. The
  hover card variant is unchanged. The truncation contract (current version truncates first, arrow and
  target stay whole) stays.
- **Automation card.** Policy, baseline (with Record), last run and notification state as a short
  definition list. Per-service "no notification requested" lines collapse to one value whose InfoHint
  lists the services; a notification failure stays its own visible row. The inline "check stack
  updates" button goes; the header keeps it.
- **Storage card.** "No backup" and "Unknown size" appear once in the card subtitle as counts whose
  InfoHint names the volumes; unavailable or failed backups stay on their tile. `BackupBadge` itself is
  unchanged for other volume views.
- Phone layout: approval rows stack as cards with the switch on the right.

### Break map
| # | Row kind | Case | Decision | Entry boundary | Test | Red mutation |
|---|---|---|---|---|---|---|
| B1.1 | external data entry | variable/path/shape vary independently; two members need different targets | separate groups; conflicting targets give a disabled conflict row | grouping function on decoded eligibility + observed updates | producer-shaped fixture | group by variable only; enable conflict switch |
| B1.2 | external data entry | ten members, each row's `sharedWith` capped at eight | all ten listed exactly once | grouping function | fixture with capped previews | membership from `sharedWith` |
| B1.3 | identity change / late response | existing dirty draft, stale base text, another stack's draft | existing draft kept; proposal carries this stack's id and exact base | toggle → editor proposal consumer (`use-env-write-draft.ts`) | test through the real toggle and consumer, draft bytes asserted before and after an eligibility refetch | overwrite dirty draft; accept other stack |
| B1.4 | external data entry | second member's layout unsupported | no handoff, snippets for all members | in-memory edit builder | test with a mixed layout | hand off the first edit |
| B1.5 | consumer writes shared read result | grouping sorts or edits rows | inputs frozen; query data unchanged | grouping function | frozen reversed input | in-place sort |
| B1.6 | new code (copy) | new en/de keys | catalogue completeness check | catalogues | remove one German key → check fails | — |
| B1.7 | external data entry | shared variable whose other user is current, or a preview naming an outside user | conflict row, never half a write | grouping function | fixture | drop the incomplete / outsider rule |

### Acceptance cells
A1, A2.

---

## S2 Run view and action center (#859)

### Decision
- **Status block first** in the focus design of `ActionDialog` and in the current run of the
  Deployments tab (no inner box): headline in the run or outcome tone ("Deploy running", "Completed",
  "Failed at <step>"), the line "Step i of n · x of y services finished", duration and, for active runs
  advertising `canCancel`, "Request cancel" on the right. The step bar stays `ActionSteps`; the active
  segment uses a travelling bar (new keyframe next to `run-stripes` in `notifications.css`; reduced or
  off motion shows a static fill).
- **Per-container rows inside the status block, always visible**: status icon (done, running,
  waiting, interrupted, failed), service name and image reason, the stages with names (Build only when
  the plan builds), result on the right; the active stage uses the same travelling bar. Rows come from
  `deployServices` unchanged. "Finished" counts rows whose summary reached an outcome (healthy, ready,
  completed, running, healthSkipped), which matches the existing row results. A truncated projection
  keeps its rows and omits the fraction; absent, invalid or outcome-unknown projections hide the rows
  as today.
- **Below:** the Docker message box for failures (existing `RunErrorBox`; long warning sentence behind
  an InfoHint) and the raw output with its line and error-line counts. A failed run's output starts collapsed when
  the Docker message shows a mapped specific reason or a named service failure from the run's service
  projection (for example "app: Unhealthy" next to the generic `runtime.failed`), and open for generic or
  unconfirmed failures (as on main). Only surfaces that render those names collapse for them; the action
  center body does not render them and keeps the output open. Explicit open/close toggles keep working
  across surfaces.
- **Dialog chrome:** in the focus design the title is action + target (action word in its topic
  colour) and the header status badge goes (the status block carries it). Timeline and console designs
  keep their badge and bodies. `RuntimeControls` keeps every behaviour (cancel request, health wait,
  release, feedback); "Refresh run" shows only while the outcome is unconfirmed or permissions could
  not be read, because runs are followed live. The stack update dialog and the focus dialog share one
  fixed frame (`RUN_DIALOG_FRAME`): progress, results and output that opens by itself on a failure
  scroll inside it; only output the reader opens enlarges the run dialog. The footer close hint
  becomes an InfoHint next to the close button. The user shell renders the same component with its
  existing authorized controls. The Deployments tab gains no new mutation control.
- **Action center:** active runs on top with their progress; then one line per run (outcome icon,
  title in topic colour, target, time). Every line expands to the existing run body (target outcomes,
  steps, restore link, runtime controls, output with copy/export, read-health retry, "Open run"); a
  failed line additionally shows its mapped error message in the collapsed line. Topic colour by an
  explicit `ActionKind`/`EventKind` map: operations `--primary-text`, updates `--cyan`, checks
  `--info`, maintenance `--muted-foreground`; unknown kinds fall back to operations; never red; legend
  behind an InfoHint.
- **Check counts:** an update-check line shows "x of y checked" with x = `bulk.succeeded` and, when
  present, "· f failed · s skipped"; the bar shows `bulk.completed / bulk.planned` (processed). An
  unknown planned count shows the indeterminate track; a known zero shows no bar. The explicit 8 %
  minimum for failed runs goes.
- **Grouping:** only fleet upgrades group. A run folds under a parent when the parent is a
  `system.update-all` run in the list and the child is a fleet upgrade child type whose `batchId`
  equals the parent's id (`backend/internal/system/children/upgrade`). Scheduler and client correlation
  keys never group. An active child stays visible as progress inside the expanded parent; focusing a
  child by id expands its parent. A child without a listed parent renders as a normal line.
- Retention and intro sentences move behind an InfoHint.

### Break map
| # | Row kind | Case | Decision | Entry boundary | Test | Red mutation |
|---|---|---|---|---|---|---|
| B2.1 | external data entry | projection absent, invalid, truncated, outcome unknown | truncated keeps rows without fraction; others hide rows | `parseDeployServices` through the activity mapper into the status block | mapper + render test per shape | print fraction when truncated; drop truncated rows |
| B2.2 | persisted transitional state | run settles while the dialog is open | headline, cancel and refresh follow the live detail | RunFocus from live detail | subscription push, synchronised on the displayed failed headline | snapshot status at mount |
| B2.3 | identity change / late response | parent after children, children before parent, orphan, non-fleet batch key | group only under a listed `system.update-all` parent; others normal lines | grouping over mapped summaries | both orders + orphan + scheduler key through the real summary mapper | group any `batchId`; order-dependent grouping |
| B2.4 | consumer writes shared read result | grouping moves rows | cached list unchanged | grouping function | frozen input | in-place splice |
| B2.5 | new code | unknown kind | operations colour | topic map | unit test | undefined tone |
| B2.6 | transport parity | Direct vs Edge run detail | same status block | mapper + status block | Direct- and Edge-shaped detail fixtures | drop one path's service projection |
| B2.7 | external data entry | bulk planned unknown / zero / partial settlement / retry | counts and bar as above | check count builder | unit tests | use completed as checked |

### Acceptance cells
A3, A4, A5.

---

## S3 Dashboard (#860)

### Decision
- **Runtime-failure attention item.** Every container with `fleetState(container, host) === "down"`
  (matching container incarnation, currently stopped, reachable over Direct or Edge), taken from the
  same visible host and container sets that feed the ring, becomes an attention item `runtimeFailed`
  with container name, host and a link to its detail. It enters the Problems aggregation and the
  headline names it even when another attention item sorts first. Failed deployments stay their own
  category.
- **Count units.** Problems counts runtime failures per container. The ring's red filter counts fleet
  units (a Compose stack is one unit with its worst state; standalone origin groups paint members), so
  its number can differ; the red chip's tooltip states the unit and keeps the separate down and
  unreachable counts.
- **Headline:** with runtime failures it names them ("1 container failed – <name> on <host>"; more
  than one: "N containers failed" with the first name).
- **Single counts:** ring and chips keep the counts; the ring legend, the fleet line counts and the
  "N stopped hidden" sentence go. A "Fleet figures" InfoHint beside the chips (and below the line view)
  keeps the totals reachable: stacks and groups with running/total containers, red units by cause
  (failed container vs disconnected host), the exact hidden-stopped count, and in line mode the units
  with updates.
- **Ring membership (AUTO-4):** only containers the ring draws count as runtime failures: stack members
  and the origin groups outside Compose. A Compose container without a Docklet stack is not drawn today
  and so not counted (follow-up).
- **Host cards:** no "Metrics not available yet" hint in `HostPulse`; a dash with the reason in an
  InfoHint. Capacity keeps its hint. "Open" on a crashed container goes to its detail page.
- **Empty widgets** on the admin dashboard (attention empty, vulnerabilities without readable data,
  unconfigured service widgets, applications without URLs) render one row with their action: the grid
  slot gets a one-row span and a compact card (title and body side by side) while empty in the view;
  the compact bodies render only with that explicit flag, so edit mode and the user dashboard keep
  their layouts. In view mode the grid uses `grid-auto-flow: row dense`;
  in edit mode it keeps saved sizes and order without dense packing. Keyboard traversal follows DOM
  order (saved order); a test asserts the order. Partial vulnerability data, never scanned, scanning
  disabled and query error stay distinct; the duplicated unavailable sentence appears once. The user
  dashboard keeps its current widgets (opt-in prop).
- Page subtitle behind an InfoHint.

### Break map
| # | Row kind | Case | Decision | Entry boundary | Test | Red mutation |
|---|---|---|---|---|---|---|
| B3.1 | external data entry | retained `down` on a Direct agent with unavailable inventory, Edge offline host | not counted | attention builder via `fleetState` | dashboard fixture | bypass reachability |
| B3.2 | external data entry | intentional stop; stale incarnation | not counted | attention builder | fixtures | count any stopped / ignore incarnation |
| B3.3 | external data entry | hidden Unraid group; host filter | not counted, as in the ring | dashboard visible sets | fixture | build from unfiltered sets |
| B3.4 | external data entry | stack with failed deploy and a failed container; mixed Compose/origin groups | two Problems entries; chip tooltip units | Problems aggregation | fixture | merge categories |
| B3.5 | consumer writes shared read result | builder over cached inventory | inputs unchanged | builder | frozen out-of-order rows | in-place sort |

### Acceptance cells
A6.

---

## S4 Lists and secondary pages (#861)

### Decision
- Stacks: ports through `TruncatedList` in table and card; unknown/not-checked update state of a
  stopped stack as the quiet dash; the footer keeps displayed/total/hidden counts, the help sentence
  moves behind an InfoHint.
- Containers: a confirmed Compose origin renders as plain text in the row with its explanation and
  source in the text's tooltip; unconfirmed or unknown origin keeps its badge. Detail and inspector
  unchanged.
- Host blocks of one page share column widths on wide screens: `HostBlocks` gets an opt-in shared
  column template used by Stacks and Containers only; the fit-view card switch still measures each
  block, so phone layouts keep the card views. Images, Volumes, Backups and Settings are unchanged.
- Security without readable data on every host in scope: one empty state naming the hosts and their
  reasons, with "Scan now". Scanning disabled, never scanned, query error and partial hosts keep their
  own states and actions; per-host banners stay when some hosts have data. Known image rows of the
  failed batches (marked unavailable) stay reachable below the empty state in one disclosure with
  the existing Images view; the `tab=images` link opens it.
- Hosts: connection, address, Docker version and last contact visible; digests, file ownership checks,
  contract version and tools image under a "Technical details" disclosure in the card. The Settings
  agent panel is unchanged.
- Update dialog: a table of services with an update (service, current → new); "No update: a, b" lists
  only services whose check is known current; unknown, locally built and failed-check services stay
  individually visible with their reason. Service selection, manual-version hints, baseline refusals
  and restore controls stay. The per-service strategy is summarised once ("Strategy: rebuilds only ·
  default") and the per-service strategy with its source shows on expand, with "Edit in Compose editor";
  strategies stay Compose labels, the dialog has no strategy editor.
  The restore sentence moves behind an InfoHint.
- Page subtitles through `PageHeader` info mode on Stacks, Containers, Security, Hosts and Dashboard.

### Break map
| # | Row kind | Case | Decision | Entry boundary | Test | Red mutation |
|---|---|---|---|---|---|---|
| B4.1 | external data entry | security: all hosts unavailable vs disabled vs never scanned vs query error vs partial | single empty state only for all-unavailable | security state selector | fixture per state | merge states |
| B4.2 | external data entry | update dialog: current vs unknown vs failed vs local | "No update" only for known current | dialog row builder | fixture per state | treat unknown as current |
| B4.3 | external data entry | opt-ins | other callers unchanged | shared table/host blocks | Images and Volumes render unchanged | apply shared template globally |

### Acceptance cells
A7.

---

## S5 Container update state (#862)

### Decision
Producer map: the containers list reads `ContainerSummary.updateInfo`, keyed by container id with an
image-id fallback (`backend/internal/image/container_observations.go`). A stack check stores
`project::<id>::<service>` records without a container id (`backend/internal/updater`), and the
planner limits container checks to standalone containers, so a Compose container lacks `updateInfo`
right after a successful stack check. The stack page reads `ProjectDetails.updateInfo.serviceUpdates`.

Rule (AUTO-3): the row shows the stack page's state for its service, marked "Stack check" in the row
and named in the inspector ("Stack X checked service Y: …"); it never claims more identity than the
stack page proves. Join rule (a display projection over the raw same-host batch that `inventory.ts`
already fetches) — a container row takes its stack service's observation only when all hold:
1. the container DTO carries no `updateInfo` at all (an own observation, including an own error,
   always wins; a mapped "unchecked" caused by a reference mismatch is not "absent");
2. the container's origin is Compose, it is not a one-off run (`com.docker.compose.oneoff`), its label
   names exactly one visible project by effective name (no tie-break) and that project reports no
   same-name peer (`composeNamePeers`, which also covers archived peers the list omits);
3. the project's `runtimeServices[]` lists this container id under the service named by
   `labels["com.docker.compose.service"]` (positive membership);
4. the container's full image reference (with digest syntax) matches the service entry's `imageRef`
   and the stored observation (the stack page's own identity check), and known platforms do not differ
   (canonical aliases and default variants exactly as `platformmatch.Equal`, containerd's strict
   normalization, e.g. `linux/arm` = `linux/arm/v7`, `linux/arm64/v8.0` = `linux/arm64`);
5. the observation's check time is not before the container's creation (a replacement after the check
   keeps "Not checked").
A malformed optional project observation never removes the container row; it stays as today.
Sorting uses the same projection; the page has no update filter. Project refusals, drift and missing
inputs keep their current behaviour. Container commands keep using the container's own state. No wire
change.

### Break map
| # | Row kind | Case | Decision | Entry boundary | Test | Red mutation |
|---|---|---|---|---|---|---|
| B5.1 | external data entry | Compose row without own observation, matching service (current / available) | shows the service state, also in sort and filter | projection at the Containers list entry | producer-shaped fixture from a stack check record, visible rows | skip the join |
| B5.2 | external data entry | own observation present, including an own error | own wins | rule 1 | fixture | prefer service |
| B5.3 | identity change | same-host ownership tie; archived same-name peer | no join | rule 2 | fixtures | lexical tie-break; ignore peers |
| B5.4 | external data entry | container not in `runtimeServices` (unbound replica); one-off run | no join | rules 2–3 | fixtures | use the service label only; admit one-offs |
| B5.5 | external data entry | digest mismatch; platform mismatch | no join | rule 4 | fixtures | compare mapped refs; ignore platform |
| B5.6 | identity change | container recreated after the check | no join | rule 5 | fixture | ignore creation time |
| B5.7 | consumer writes shared read result | projection over cached inventories | new objects | projection | frozen inputs | assign into row |
| B5.8 | transport parity | Direct and Edge hosts with a same-name stack | per-host projection, no mixing | inventory reader | reader test with two hosts | — (no host-specific code path) |
| B5.9 | external data entry | malformed project observation | container kept, unchecked | join | reader test | remove the isolation |
| B5.10 | new code (UI) | joined state | marked in row and inspector | row, inspector | page test | drop the mark |

### Acceptance cells
A7 (#862 part).

---

## S6 Redeploy confirmation (#863)

### Decision
- "Pull & Redeploy" in the stack header: when the stack shows drift, the gesture opens the existing
  drift dialog directly (one dialog). Otherwise it opens `ConfirmDialog` (stack name, "pulls the images
  and recreates the containers"). On confirm the handler re-reads the stack from the current query
  data: same stack id, not busy, command still allowed and no drift; if drift appeared it switches to
  the drift dialog, otherwise on any mismatch it closes without sending. The recheck reads the
  cached stack and redeploy capability, not only the last render. Cancel and Escape return focus to
  the Pull & Redeploy button (to the stack header when the button became disabled); a dialog opened
  by the confirm keeps its focus. Other redeploy entry points
  (list menu, bulk, recovery) keep their current behaviour.
- "Check all hosts for updates" stays one click. After admission (the scheduler run id resolved to the
  activity id) the button shows "Check started" with "Show run", which opens that run in the run window
  (the same route the partial-result toast uses); the note leaves when the run settles. Terminal counts
  and errors stay as today.

### Break map
| # | Row kind | Case | Decision | Entry boundary | Test | Red mutation |
|---|---|---|---|---|---|---|
| B6.1 | identity change / late response | drift or stack identity changes while the confirmation is open | recheck at confirm | confirm handler | test changing query data while open | send without recheck |
| B6.2 | late response | admission held; run settles later | note only after admission, links the admitted id, leaves on settle | check action | held-admission UI test | show while busy before admission |
| B6.3 | late response | admission refused | no "Check started"; existing error | check action | test | announce before admission |

### Acceptance cells
A8.

---

## Acceptance

Sandbox H/D/E through the admin hub UI, kit browser method: desktop H/de/1440 and D/en-US/1440, phone
E/de/390. Each fixture-dependent cell starts with a read-only preflight witness that the state exists;
a failed preflight is a runner fault, fixed in the run.

| Cell | Behaviour | Hosts/paths | Fixture and preflight | Observed by the runner |
|---|---|---|---|---|
| A1 | approval line: one line, groups (two services sharing one variable and target; a second variable with another target), switch → one editor draft with both labels → save → group leaves the line, services allowed | H desktop, E phone | M60 `var-shared` + NOOPT setup (m60-prep.py); preflight eligibility refusals | line count, draft text, labels and eligibility after save |
| A2 | pending update and a failed check in one stack: count badge not red, failed marker on the row | D | two-image project: one known candidate, one image with a failing registry read; preflight both states in one stored project response | badge `data-tone`, row marker |
| A3 | run window: running redeploy with a witnessed active stage (delay method or M54 health wait), completed, failed (M54 unhealthy fixture): status block, per-container rows, travelling bar, Request cancel on a `canCancel` run, no refresh on settled confirmed runs, failed headline, Docker message, output collapsed for the mapped unhealthy reason | H desktop, E phone | M57 delay / M54 health fixtures | DOM slots and states, screenshots |
| A4 | Deployments tab of the same runs shows the same status block (no runtime controls) | H | A3 runs | run id, DOM |
| A5 | action center lines, topic colours, every line expandable, partial all-hosts check with "x of y checked" (succeeded) and processed bar | H, D | M52 partial method (one D target fails); preflight run metadata | counts vs `metadata.bulk`, tones |
| A6 | crashed standalone container: headline names it, Problems counts it, ring segment red; empty widgets one row; no metrics hint | H | M17 exit fixture adapted to a labelled standalone workload; preflight a current-id `down` condition; widget preferences default, no app URLs | headline text, Problems delta, widget slot heights |
| A7a | stacks list: four exposed ports show two + "+2"; stopped stack shows the dash | H desktop, E phone | port fixture + stopped fixture | DOM |
| A7b | #862: Compose container shows the stack service state after a stack check, with no own observation | H, D | M57 U1 stack-only check; preflight service observation present and container `updateInfo` absent | row state equals stack page |
| A7c | security single empty state with Scan now; hosts technical details collapsed; update dialog table | H | preflight the security DTO no-data state | DOM |
| A8 | Pull & Redeploy: cancel sends nothing, confirm admits one run; all-hosts check shows "Check started" and focuses the exact run | H | REG stack | redeploy POST count, activity id |
| REG | standard regression | H, D, E | reg.mjs | reg results |

**Exclusion rule.** Only these exclusions exist; everything else counts:
- E1 fleet grouping (A5 grouping part): the sandbox has no fleet upgrade run and producing one needs
  the package feed method of an earlier milestone. Runner check: if the activity list holds a
  `system.update-all` run with children, grouping is checked live; otherwise the runner records the
  named automated tests for B2.3 and their CI run. Effect: the grouping part does not fail A5 when no
  fleet run exists; the rest of A5 counts.
- E2 mixed failed check (A2): if the preflight cannot produce a failed check and a pending update in
  one stored response after a fixed runner attempt, the runner witnesses both states separately on D
  and records the automated mixed-service test. Effect: A2 passes on those witnesses; a wrong tone in
  either witness fails it.
Defaults: request budget advisory; delta runs by sub-part; multi-host cells only where behaviour
crosses the remote path (A2, A5, A7b); exact main as a delta run.
