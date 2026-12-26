# Everyday polish (M62)

Status: M62 design (#883; #483, #475, #646, #866 and four #880 items). Base: main
482ab8addd8f19916c14c8f25f4ac551c20cfff1. Web only: no API, schema, migration or wire change. A step
that finds it needs one stops and records a dependency gap. Maintainer decisions at kickoff
(2026-12-16): all app times use the hub zone (K-1); Compose containers without a Docklet stack get their
own fleet ring group (K-2); the backend checked-image identity from #866 is not planned (K-3); plan and
acceptance matrix as below.

## Goal and rules

Small fixes that make daily use smoother. The calm UI rules (see [calm UI](calm-ui.md)) apply to every
changed screen. Times shown to people use the effective hub zone from the app's `IntlProvider`
(`useHubTimeZone`), never the browser zone; wire values (ISO strings sent to the API) stay UTC.

## Step plan

| Step | Issues | Light | Owner | Done when |
|---|---|---|---|---|
| S1 deep link after local sign-in | #483 | red (auth) | main thread | break map B1 green with red proofs; `none`/`proxy` unchanged |
| S2 hub-zone times | #475, #880 "Raw timestamps" | yellow | worker A | every display named below renders in the hub zone in EN and DE; a test fails when the browser zone is used |
| S3 disruptions loading and health deep link | #880 "Container no longer exists while loading", "Health deep link and missing strip" | yellow | worker A (after S2, same worktree) | rows B3 green |
| S4 run, action center and dashboard follow-ups | #866, #880 "Refusal headline repeats the full sentence" | yellow | worker B | each #866 item fixed with a test or closed with the decision below; rows B4 green |
| S5 fit view remeasure | #646 | yellow | main thread | row B5.1 green with red proof; B5.2 reproduced with the real overview components and fixed, or closed with the reproduction evidence |

Owned paths beyond the milestone description: S3 adds a read-only per-host answer accessor in
`web/src/data/inventory-recovery.ts`; S2 (K-1) adds the shared `HubIntlProvider` in `web/src/app/i18n`
and uses it in `web/src/test/render.tsx`. Workers A and B run in parallel (disjoint paths). S1 and S5
are main-thread steps. Order of
integration: S1 → S5 → S4 → S2+S3.

## S1 Deep link after local sign-in (#483)

### Decision
- `AuthGate` stores `{ from: pathname + search + hash }` in router state when it redirects to `/login`
  in `local` mode (also after a `docklet:unauthorized` session expiry).
- `ProductLoginPage`, once the signed-in user is known in `local` mode, navigates to `state.from` if it
  is a safe in-app target, else to `/dashboard` as today. The same rule applies to administrators and
  simple users; route guards (UserShell allowlist) still decide what a simple user may open.
- Safe target: a string that starts with exactly one `/` (not `//`, not `/\`), contains no control
  characters or backslashes, and whose normalized pathname (dot segments resolved) is not `/login` or
  `/setup`. Anything else falls back to `/dashboard`. The value comes only from router state (read with
  `useLocation`), never from a URL parameter.
- `none` and `proxy` modes, setup and the mandatory password change keep their current targets: the
  password change still goes login → dashboard → setup, and `SetupGate`'s redirect to `/login` carries
  no target.

### Break map
| Row | Risk | Test | Red mutation |
|---|---|---|---|
| B1.1 | target lost (query/hash dropped) | signed out, `/containers/<id>?tab=logs#x` → login → after sign-in the same path, search and hash | store `location.pathname` only |
| B1.2 | open redirect via state | `from` = `//example.com/x`, `/\example.com`, `https://example.com`, control characters, non-string → `/dashboard` | drop the double-slash check |
| B1.3 | loop to `/login` or `/setup` | `from` = `/login?x`, `/a/../login`, `/setup` → `/dashboard` (asserted destination, not a timeout) | drop the `/login` exclusion |
| B1.6 | session expiry and simple users | `docklet:unauthorized` on a stack page → login → back on that page; simple user on an assigned `/stacks/<id>?tab=logs` returns there; the form's rerenders and query invalidation keep the target | store the target only on the first redirect path |
| B1.4 | other modes change | `none`/`proxy` render as before (existing mode-matrix tests stay green) | — (existing tests) |
| B1.5 | direct `/login` | opening `/login` without state → `/dashboard` after sign-in | default to `state.from ?? ""` without fallback |

### Acceptance cells
A1.

## S2 Hub-zone times (#475, #880 "Raw timestamps")

### Decision
- Hub backup list and restore dialog, repository check result and backup target check result format
  with the hub zone (`useFormatter().dateTime` or a helper that takes the zone).
- Logs: `formatLogStamp`/`formatLogSpan` take the zone (cache key includes it; "same day" is computed
  in that zone). Density bin labels, pattern-mode span chip and bin hint, pattern-slice span and line
  times use it. The pattern-mode custom range inputs (`datetime-local`) show and parse the hub zone, so
  the typed range matches the labels next to it.
- Disruptions page: bucket accessible label, the combined window range and its line times use the hub
  zone instead of raw ISO.
- Pattern-mode range inputs reuse the schedule rule's zone conversion (`zonedTimeToInstant` in
  `web/src/domain/schedule.ts`: earlier fold, forward gap) with its validation; an applied UTC range is
  not reinterpreted when the zone changes.
- Central formatter (`web/src/domain/format.ts`, K-1): it formats with the active hub zone, so every
  caller (history axis, update panel, restore points, Deployments, health
  probe line) follows the hub zone. One shared `HubIntlProvider` (used by the app and by the test
  render helpers) computes the zone with `useHubTimeZone`, writes it synchronously to the formatter's
  module value during its own render (before its children render) and passes it to `IntlProvider`; a
  zone change re-renders every intl context consumer. The formatter cache key includes the zone.
  Relative durations and countdowns stay instant-based.

### Break map
| Row | Risk | Test | Red mutation |
|---|---|---|---|
| B2.1 | browser zone used | each named display with hub zone ≠ test process zone renders the hub-zone wall time (EN and DE) | remove the zone argument at one site per family (backups, logs, disruptions, central formatter) |
| B2.2 | wire values shifted | pattern-mode range sends the same UTC instants for a typed hub-zone wall time; slice reads unchanged | parse the input in the process zone |
| B2.3 | day boundary | log span across hub-zone midnight shows dates; same hub-zone day does not | compute same-day with `toDateString()` |
| B2.4 | zone arrives or changes after mount (K-1) | a mounted consumer moves from the UTC fallback to the fetched hub zone, and again after a saved zone change, with unchanged data and locale; admin, simple-user zone endpoint, demo settings; expected wall times are literals | set the module zone in an effect after children render |

### Acceptance cells
A2.

## S3 Disruptions loading, health deep link and strip

### Decision
- Disruptions: only a successful, current (not stale, not failed) inventory answer for the host can
  prove absence. A combined-window participant whose host inventory has not answered yet shows "Host
  inventory still loading"; one whose host answered with a failure or a stale snapshot, or is offline
  without a current answer, shows "Host inventory unavailable, container unknown"; only a current
  answer without the container shows "Container no longer exists". Standby follows the actual answer.
  The lane name link follows the same predicate. Participants without an id re-resolve from the live
  inventory once it becomes current; resolved ids stay frozen (S2.11 rule) and running reads are not
  restarted. The per-host answer state comes from the web inventory owner
  (`web/src/data/inventory-recovery.ts`, a read-only accessor; no wire change).
- Health deep link (`?tab=health&service=…`): after the initial scroll, the target stays centred while
  the layout above and around it settles (bounded layout stabilisation, at most 10 s, observed with a
  `ResizeObserver` on the tab content); a user wheel, touch or key scroll ends it; the programmatic
  scroll is not user intent; a new target or stack restarts it; background polling never moves the page
  afterwards.
- History strip: while the history read is pending the row shows a loading line; without a history
  reference (no container name) it shows "No availability history for this service yet". The
  container page keeps showing no strip.

### Break map
| Row | Risk | Test | Red mutation |
|---|---|---|---|
| B3.1 | false "no longer exists" | from the real aggregate producer: host pending → loading text; online host with failed batch, stale snapshot, offline → unavailable text; standby with a current answer and current empty answer → missing text | treat a failed or stale answer as current |
| B3.2 | stale resolution | pending participant resolves to a link after the host batch arrives; S2.11 frozen ids unchanged; other participants' reads not restarted | freeze unresolved participants |
| B3.3 | scroll before settle | target second service settles fast, first service expands later: target ends in the viewport; explicit wheel/touch/key scroll stops the correction | stabilise only on the target's own reads |
| B3.4 | silent missing strip | no history ref → explanation; pending → loading line; error, all-nodata and no-container keep their texts; container page shows no strip | omit the explanation |

### Acceptance cells
A3, A4.

## S4 Run, action center and dashboard follow-ups (#866, #880 refusal headline)

### Decision
- Refusal headline: `activity.runtime.busy` → "Target busy" / "Ziel belegt";
  `activity.runtime.cancellingConflict` → "Still cancelling" / "Abbruch läuft noch". The sentences stay
  in the `…Body` keys; run errors, error toasts and specific-failure detection point at the body keys;
  the action center shows the run error only when it differs from the body text.
- N1: add the two missing red runs (evidence only, no code).
- N2: action center collapse keyed on `focusRunId` plus a focus-request counter incremented by
  `openActivity`; tab switches and other store updates keep a manual collapse and do not re-run the
  scroll effect.
- N3: restore the plan-less legacy projection case for the non-flat path and add the flat assertion.
- N4: "Refresh run" shows only for unknown outcomes or unreadable permissions on every surface;
  confirmed active runs are followed live and need no manual read.
- N5: the focus design's restore InfoHint is titled "Restore point" / "Wiederherstellungspunkt"; the
  "Open restore" button labels stay.
- N6: the deploy progress InfoHint shows only for a running deploy or redeploy.
- N7: a cancelled run's reason shows again on the collapsed line, muted (not destructive).
- N8: the output fallback translator is created once per locale.
- S1 R3: an update card in `detail` mode with no services shows the stack-unchecked line.
- S1 R4: Record baseline stays in the Overview automation card (one place per fact); closed with this
  decision.
- S3 R10: the security widget's no-readable-images branches are reachable in dashboard edit mode and
  stay; the unused `dashboard.summary.legend.*` catalogue keys are removed (EN/DE).
- AUTO-4 gap (K-2): Compose containers without a Docklet stack form their own fleet ring group ("Compose
  without stack" / "Compose ohne Stack"). Its link opens the existing
  containers list filtered by Compose origin, which also lists stack members; the link text says
  "Compose containers". A crashed container (current-incarnation `down` condition) counts as a runtime
  failure; an intentionally stopped one stays grey; stack members are not counted twice.
- Backend image identity (K-3): not planned; it would need a contract change, and the "Stack check" mark
  stays.

### Break map
| Row | Risk | Test | Red mutation |
|---|---|---|---|
| B4.1 | sentence twice | busy and cancelling refusals (captured producer DTOs): each visible surface (toast designs, action center, run window, action dialog) shows the full sentence at most once and short labels wherever a status shows | point the headline at the body key |
| B4.2 | collapse lost | manual collapse survives a tab switch and a store update; a new `openActivity` for the same run expands again | key the toggle on the `ui` object |
| B4.3 | ring/count mismatch (K-2) | crashed orphan Compose container is drawn in its group and counted in Problems; a stopped orphan is drawn grey and not counted; stack members unchanged | keep the `origin !== "compose"` filter |

### Acceptance cells
A5, A6.

## S5 Fit view remeasure (#646)

### Decision
- A font `loadingdone` (or popup-close) reset always triggers a measurement, also when the state is
  already the initial object: the reset increments the existing measurement trigger (`fontTick`), not
  only the state.
- B5.2 (remeasure followed by a `resetKey` change stays in cards): reproduce with the real overview
  components (`overview-table.tsx`, `host-blocks.tsx`) first. Fix if reproduced; otherwise close the
  item on #646 with the reproduction attempt as evidence.

### Break map
| Row | Risk | Test | Red mutation |
|---|---|---|---|
| B5.1 | no remeasure from initial state | 600 px container, table 590 → 700 after font load (direct and after a popup closes): view leaves the overflowing table | reset sets state only |
| B5.2 | stuck in cards after reset | remeasure then `resetKey` change with a table that fits ends in table (if reproduced) | the reproduced cause |

### Acceptance cells
A7.

## Acceptance

Sandbox H/D/E through the hub UI with the kit browser method: desktop H/de/1440 and D/en-US/1440,
phone E/de/390. The hub runs in `local` sign-in mode for A1 (preflight). For A2 the hub zone is set to
a zone whose offset differs from the browser's (preflight both values). Each fixture-dependent cell
starts with a read-only preflight witness; a failed preflight is a runner fault, fixed in the run.

| Cell | Behaviour | Hosts/paths | Fixture and preflight | Observed by the runner |
|---|---|---|---|---|
| A1 | admin signed out: `/containers/<id>?tab=logs` → login → same URL with the Logs tab; simple user signed out: assigned `/stacks/<id>?tab=logs` → login → same URL; `/login` directly → `/dashboard` for both; session cookie removed on a stack page and a protected read triggered → login → back on that page | H desktop | admin and one simple user with an assigned stack; local mode | URL after sign-in, active tab |
| A2 | hub-zone times: hub backups list and restore dialog, repository and target check lines, log density labels, pattern-mode span and custom range, disruptions bucket label and window times (plus central-formatter surfaces stack Deployments, history axis) | H desktop de and en | hub zone ≠ browser zone (preflight both); a real hub backup, real repository and target check results (`lastCheck`), one log stream, one disruption; API instants recorded | displayed wall time equals the hub-zone conversion of the API instant |
| A3 | disruptions window while E's inventory is unavailable: a fresh selection with an E participant shows the unavailable text, not "no longer exists"; after E returns, the name links | H desktop, E | down-history buckets with participants on H and E (baseline method); E agent stopped (baseline method); only inventory is held, history reads complete | participant text and link |
| A4 | stack `?tab=health&service=<second service>` on phone: target row in the viewport (browser bounds) after the page settles; existing no-container and all-nodata states show their texts | E phone | real two-service health fixture | row bounds, texts |
| A5 | busy refusal of a competing command: preflight a `run.busy` reply; the toast shows a short headline and the sentence once | H | M57 scoped registry delay holding a running action | headline and body text count |
| A6 | action center collapse survives a tab switch; restore-point hint title; cancelled run reason on the collapsed line; empty detail update card shows the unchecked line; (K-2) crashed orphan Compose container on D with a witnessed current `down` condition is drawn and counted, a stopped orphan sibling is drawn grey and not counted | H, D | M54/M57 run fixtures; labelled orphan Compose project on D; each subpart has its own preflight | DOM states |
| A7 | containers and stacks lists: table at 1440, cards at 390, resize 390 → 1440 returns to table; cold reload at 1440 ends in table; delayed web fonts at 1440 (font responses held, cache disabled): after the late `loadingdone` the list ends in the widest view that fits | H desktop | default fixtures and layout preferences (preflight) | rendered view per width |
| REG | standard regression | H, D, E | reg.mjs | reg results |

**Exclusion rule.** Only these exclusions exist; everything else counts:
- X1 late font load (A7 font part): if the baseline run cannot make a web font finish after the first
  measurement (delayed font response witnessed by a `loadingdone` event after first layout), the runner
  records the B5.1 automated test and its CI run instead. Effect: the font part does not fail A7; the
  width and resize parts count.
- X2 pending host inventory (A3 loading part): if the baseline cannot hold one host's inventory batch
  pending while the disruptions page renders, the runner checks the offline variant only and records
  the B3.1 automated test. Effect: A3 passes on the offline variant; a wrong text there fails it. X2
  never covers the offline variant.
- X3 producer states covered by automated evidence (fixed at kickoff, not conditional): the persisted
  busy/cancelling refusal presentation in toast, action center and run window (A5; B4.1 with captured
  producer DTOs), and the nameless live service's history explanation (A4; B3.4). The runner records
  the named tests and their CI run. Effect: these parts do not fail A4 or A5; the practical parts count.
- X4 cancelled run reason (A6 subpart; maintainer 2026-12-17 after candidate run 2): the ordinary cancellation paths the
  runner can drive (activity completion and the local runtime cancellation branch) clear the error text, so the cancelled
  runs witnessed in candidate run 2 carry no reason; only a remote run cancelled before dispatch stores one. The runner records
  the automated N7 test and its CI run. Effect: this subpart does not fail A6; the other A6 parts count.
Defaults: request budget advisory; delta runs by sub-part; multi-host cells only where behaviour
crosses the remote path (A3, A6 orphan part); exact main as a delta run.
