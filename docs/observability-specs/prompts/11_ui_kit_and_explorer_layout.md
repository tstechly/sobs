# Prompt 11 — UI kit and explorer layout

Four PRs, one prompt each. Copy the **Common** block plus **exactly one** PR block into a fresh
coding-agent session at the repo root. Order: PR 1 first; PR 2 and PR 4 after it, in any order;
PR 3 after PR 2.

---

## Common (copy with every PR block)

You are implementing part of `docs/observability-specs/specs/11_ui_kit_and_explorer_layout.md` in
the SOBS repo (Go server in `go/cmd/sobs`, embedded chDB, Jinja-subset templates in repo-root
`templates/`, static assets in `static/`). Read the spec first. It is the source of truth. This
prompt only adds how to work. The UI gap list it comes from is
`docs/observability-specs/05_UI_LOOK_AND_FEEL.md`.

**Hard constraints (read before editing):**
- **Golden corpus.** `go/goldenreplay` byte-diffs every captured route against
  `go/testdata/golden.tar.gz`. This spec changes **no captured byte**:
  - Don't edit `templates/base.html` or any captured template (`logs.html`, `traces.html`,
    `custom_dashboard_view.html`, `rum.html`, `ai.html`, …). `base.html` holds its CSS inline, so
    one changed character there changes every captured page. Shell and legacy-page work is
    spec 12.
  - Check with `git diff --stat main -- templates/`: only templates that aren't rendered by a
    captured route may appear. To test a template, find its route and
    `grep -c '"<path>' go/testdata/manifest.json` (must print `0`).
  - New files under `static/` are fine: `/static/` serves the tree as is, and only
    `sobs-ansi.js` and `rum.*` are captured. Editing `static/sobs-timezone.js` or
    `static/date-range-picker.js` changes no capture, but every legacy page loads them: any
    behaviour you add must be opt-in (a new `data-` attribute), so pages that don't opt in
    behave exactly as before.
- **Kit loading.** Pages call `ui_assets()` as the first line of `{% block content %}` (spec
  §2.1), never in `<head>`: boosted navigation swaps only `#mainContent`. So `sobs-ui.js` runs
  again on every swap. Make it idempotent, keep all state on `window.SOBS.ui`, and create the
  offcanvas inside `#mainContent`. The script tag is above the rows, so never call `init()`
  inline: schedule it on `DOMContentLoaded` and on `htmx:afterSettle`, registered once (spec
  §2.1). Read `base.html:732-770` (`hx-boost`, `SOBS.onElementCleanup`,
  `SOBS.whenBootstrapReady`) and `e2e/chart-reinit.spec.ts` before writing any JS.
- **Don't redo specs 05/06/08.** Query syntax, facet computation, `cols`, the logs volume query
  and the span `detail=1` payload are theirs. If the page you're styling doesn't have one of
  them yet, stop at the styling and say so in the PR description. Don't add `kvRemove`, a
  second timeseries builder, or a log-detail endpoint.
- **Time window stays per handler.** Use `pageWindow` and the two new helpers in
  `page_window.go`. Read no time parameter in `baseContext`.
- **Escaping.** Panel and palette code sets text with `textContent`. Never build HTML from
  payload strings. URLs with user values are built in Go or with `URLSearchParams`.
- **Templates.** Only constructs that `templates/_page_header_macros.html`,
  `_filter_macros.html` or `metrics_anomaly.html` already use; the template engine is a Jinja
  subset written in Go. No new Go module, JS library, CSS framework or font file.
- **CSS.** Every class starts with `sobs-`. Colours only in the token block. No selector on a
  bare Bootstrap class or element. Check contrast in light **and** dark (spec §2.2).
- **Accessibility.** Rows that open the panel are focusable and work with Enter/Space; focus
  returns to the row on close; icon-only controls have an `aria-label`; status is never colour
  only.
- **Coverage floor** `go/COVERAGE_FLOOR` (85.0 %) must still pass; new Go code needs tests in
  the same PR.

**Verification (every PR):**
- from `go/`: `gofmt -l ./cmd/sobs` prints nothing; `go vet ./... && go test ./...` passes
- `npm run test:ui` (PR 1 adds it) and `npx playwright test` for the e2e case you touched
- replay must pass **without** re-capture:
  `CHDB_LIB_PATH=… go test -tags chdb -run TestGoldenCorpus ./goldenreplay/...`
  (no local libchdb: run it in the `Dockerfile.capture` image or CI, see `go/CHDB_PIN.md`; if
  you can't, say so and leave the PR as a draft)
- open the page in a browser: light and dark, 1440px and 390px wide, keyboard only

**PR description lists:** new and edited files, `git diff --stat main -- templates/` output,
replay result (no re-capture), test commands with results, which spec 05/06/08 PRs were present
on main and what was skipped because one wasn't, and screenshots (light, dark, narrow).

---

## PR 1 — the kit

**Goal:** spec §2 and the node check from §6. Nothing changes visually unless an uncaptured
page adopts the kit.

**Steps:**
1. Read `base.html:1-40` (theme bootstrap), `:1640-1645` (`SOBS.echartsTheme`, `SOBS.cssVar`),
   `templates/_page_header_macros.html`, `static/date-range-picker.js`,
   `static/sobs-timezone.js`.
2. Write `scripts/test-sobs-ui.js` first (`node:assert`, a stub `window`/`document`): the six
   `svcIndex` vectors from spec §2.3, `-1` for `''`, and double-load keeps one `SOBS.ui`. Add
   `"test:ui"` to `package.json` and the CI step next to `npm run typecheck:rum`.
3. `static/sobs-ui.js`: `svcIndex`, `svcColor`, `chart`, `zoomToWindow`, `panel.open`, `init`.
4. `static/sobs-ui.css`: token block, then the classes in spec §2.2. Pick the palette and check
   contrast; put the measured ratios in the PR description.
5. `templates/_ui_macros.html`: `ui_assets`, `time_pill`, `query_bar`, `empty_state`.
6. `windowLinks` and `windowLabel` in `go/cmd/sobs/page_window.go` (create the file as spec 03
   §3.5 defines it if no spec has landed yet), with table tests.
7. `static/sobs-timezone.js`: opt-in `data-ts-format="short"` (spec §3.4). Elements without the
   attribute must render exactly as before; run `npx playwright test` to confirm.
8. Adopt on one uncaptured page if any exists on main (`ls templates/` for `services.html`,
   `metrics_explorer.html`, `service_map.html`, `traces_explore.html`, `logs_explore.html`):
   `ui_assets()` plus the time pill. If none exists, add no demo page; say so.

## PR 2 — explorer layout

**Precondition:** PR 1 merged; spec 06 PR 2 (`logs_explore.html`) and/or spec 05 PR 2
(`traces_explore.html`) merged. Do the pages that exist; list the missing one in the PR
description.

**Goal:** spec §3.

**Steps:**
1. Read the page's handler and template, and spec 05 §3 / spec 06 §3, so you know which
   context values already exist.
2. Skeleton (spec §3.1): header with pill, query bar, strip, rail + list. Move, don't rewrite:
   the facet values, links and counts keep coming from the same context.
3. Rail styling (spec §3.2). Keep the +/− link targets byte-identical to before.
4. Strip. Logs: move spec 06 §3.2's chart onto `SOBS.ui.chart` and the level tokens. Traces:
   only if spec 05 PR 3's timeseries builder exists (the handler accepts `viz=timeseries`:
   `grep -rn '"timeseries"' go/cmd/sobs/handlers_*explore*`, or `exploreSource` exists); call
   it with `group=status`, `measure=count`. Otherwise no traces strip.
5. Rows (spec §3.4): `sobs-rows`, `data-lvl`, short time, quiet OK, `sobs-svc`.
6. Empty state with precomputed links (spec §3.5).
7. Handler tests render the real template and assert the items in spec §6.

## PR 3 — side panel and columns

**Precondition:** PR 2 merged.

**Goal:** spec §4.

**Steps:**
1. Row wiring in `SOBS.ui.init` (spec §4.1), including the ignore rules for inner links and
   text selection.
2. Log panel from the row's existing `<details>` content (clone, don't fetch). Confirm the
   `<details>` still works with JS disabled.
3. Span panel: fetch `/api/traces/span/<id>?trace_id=…&detail=1`. Use
   `static/sobs-span-detail.js` if it exists (`ls static/`); if not, create it with the
   renderer spec 08 §5.2 and §8 describe, exporting one function that takes the payload and
   returns a DOM node, so spec 08 can reuse it. Check what the endpoint returns today
   (`grep -rn "detail" go/cmd/sobs/handlers_*trace*`): without spec 08 PR 2 you get the raw span
   only; render that.
4. "Add as column" and the remove links (spec §4.3). Disable at 5.
5. Remove the trace-id column from the span and trace lists (spec §4.4).
6. Playwright case: click a row, panel visible, Esc closes, focus back on the row.

## PR 4 — kit on the other new pages

**Precondition:** PR 1 merged. Do only the pages that exist on main.

**Goal:** spec §5.

**Steps:**
1. For each of `services.html`, `service.html`, `metrics_explorer.html`, `service_map.html`,
   `trace_view.html` that exists: `ui_assets()`, `time_pill` in place of the range select (where
   the page has a window), charts through `SOBS.ui.chart` (+ `zoomToWindow` on time series;
   `connect: false` for graph and flame charts), `.sobs-svc` for service names.
2. Service map and flame graph: colour by `SOBS.ui.svcColor(name)` instead of the index into
   the sorted `services` list. Don't change either payload.
3. `trace_view.html`: switch its side panel to `SOBS.ui.panel` if it used its own offcanvas.
4. Existing tests of those pages must pass unchanged, apart from assertions on markup you
   replaced; update those and say which.

**Done when (whole spec):** the spec's six acceptance items hold.
