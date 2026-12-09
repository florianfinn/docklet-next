# Deploy progress and raw output display

Two display corrections of the action dialog (#705, #706).

## Build stage only when a service builds (#705)

The per-service progress has five columns. The web currently infers a skipped
build only after the run reaches the deploy phase (`prepared`), so image-only
stacks show an empty dashed Build column throughout.

Decision: the producer reports the plan it already has. `DeployReporter.ConfigureProject`
reads the resolved Compose model before the run; it records per service
`planBuild: true` when the service declares a `build` section, and the
`deployServices` root gets `plan: true` and optional `builds: true` if any planned or observed build exists, including services beyond the 64 published rows. All three are optional keys of the existing
`v: 1` metadata; no OpenAPI or protocol change. `ConfigureProject` may run again
after build image names resolve; it recomputes the same flags. The flags describe
the effective model the deploy uses (pull policy `never` removes `Build` before
configuration, `coordinator.go`), which is what can build in this run.

Web (`deploy-services.ts`, `ServiceProgress.tsx`): the projection keeps five
segments (summary logic reads them by position); only the presentation drops
the Build column.
- `plan: true` and no row with `planBuild` → four columns (Download, Create,
  Start, Health); the Build stage is absent from the track, the header and the
  assistive text.
- `plan: true` and some rows with `planBuild` → five columns; rows without
  `planBuild` show a dashed Build segment from the start, independent of
  `prepared`.
- No `plan` (older agent, stored runs) → current behaviour.
- A row reporting an observed build without `planBuild` (defensive) keeps the
  column.

Whether a declared build actually runs depends on the deploy path (an existing
image may be reused); a planned build that is skipped is dashed after
`prepared`, as today. Health stays as is: a disabled healthcheck is already
dashed, and an image-declared healthcheck is unknown before the image is pulled.

Break map:

| # | Case | Decision | Test | Red mutation |
|---|---|---|---|---|
| D1 | image-only stack | four columns live and settled | web projection + component test; reporter test emits `plan` without `planBuild` | ignore `plan` |
| D2 | mixed stack | five columns, dashed for image-only rows from the start | projection test while running and not prepared | require `prepared` |
| D3 | old producer | unchanged five columns | projection test without `plan` | treat missing `plan` as "no builds" |
| D4 | invalid values | `plan`/`planBuild` other than `true` hide the projection like other invalid rows | parser test | accept any truthy value |
| D5 | Direct and Edge | metadata travels unchanged | existing runtime deploy progress transport test extended with the keys | — |

## Raw output rows (#706)

`RunOutput.tsx` renders each line in a three-column grid (time, stream, text);
on a phone the text keeps about 18 characters.

Decision:
- Drop the stream column. stderr keeps its tint, the "only stderr" filter and
  warning/error edges stay.
- Time as `HH:MM:SS`, muted; hidden below the `sm` breakpoint and kept as the
  row's `title` with the full millisecond time.
- `whitespace-pre` with horizontal scroll on the list instead of wrapping.
- The display trims one leading space Compose pads its progress lines with.
- Copy and Download (`run-output-text.ts`) are unchanged: full time, stream,
  original text.

Tests: component test that no stream cell renders and the text cell does not
wrap; Copy and Download text unchanged (`outputText`); folded-frame tooltip and
command indentation kept; narrow-width class hides the time. Acceptance on a
390 px viewport.

## Acceptance cells

- K-7 Direct image-only redeploy: four columns while pulling and after success.
- K-8 Edge mixed stack (one service with `build` and `pull_policy: build` and a
  slow build step, one image service) redeploy: Build column present; the image
  service's Build segment dashed while the build runs.
- K-9 Raw output of K-7 at 390 px: one row per line, horizontal scroll, no
  stream column, no time; at 1280 px short time visible; Copy and Download
  content contain time and stream; en and de.
- Old-producer fallback is covered by the projection test (stored runs from the
  previous package in the sandbox history also render with five columns; the
  runner opens one such stored run as K-10).
