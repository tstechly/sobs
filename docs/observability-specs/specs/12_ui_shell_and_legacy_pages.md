# Spec 12 — UI shell, theme and legacy list pages (re-capture R4)

Covers [05_UI_LOOK_AND_FEEL.md](../05_UI_LOOK_AND_FEEL.md) rows **#5 (legacy pages), #6–#9, #12–#17,
#21**. Priority **P1**. Effort M in total, almost all template and CSS.
Prompt: [prompts/12_ui_shell_and_legacy_pages.md](../prompts/12_ui_shell_and_legacy_pages.md).

Spec 11 built the kit in static files and used it on the new pages. This spec turns it on
everywhere: it edits `base.html` and the captured list pages.

## 0. Shape of the change

| PR | Content | Golden re-capture | Needs |
|---|---|---|---|
| **PR 1** | `base.html`: load the kit, theme tokens, grouped nav, neutral KPI numbers, shared chart theme. `logs.html`/`traces.html`: compact rows, level stripe, quiet OK, service dot, relative time label, empty-state actions. Header macro without coloured icons | **Yes — R4, every captured HTML page** (§5) | 11 PR 1 |
| **PR 2** | Command palette (Cmd/Ctrl+K): built entirely in `static/sobs-ui.js`, plus `GET /api/ui/palette` | **None.** No markup in any template; the new route isn't in the manifest | PR 1 (the kit must be loaded on every page) |

Zero DDL. No new dependency.

**Why one re-capture.** `base.html` carries its CSS inline, so *any* shell change rewrites every
captured HTML page, and each re-capture PR conflicts with every other one
(`04_IMPLEMENTATION_ROADMAP.md` §4). Everything that touches `base.html` or a captured template
therefore lands in PR 1. Nothing in PR 1 changes a handler, SQL or JSON payload.

**Order against R3.** R3 (spec 03 §9) edits `logs.html`, `traces.html` and their help pages too.
Only one re-capture PR may be open at a time. Land R3 first if it is ready; otherwise this goes
first and R3 rebases. The two don't depend on each other.

## 1. Theme (`base.html` + `static/sobs-ui.css`) — row #16

- `base.html` `<head>`: add the kit stylesheet after `bootstrap.min.css`, and the kit script
  next to the other static scripts (`base.html:738-742`). Then delete every per-page
  `ui_assets()` call and the macro (spec 11 §2.1).
- In `sobs-ui.css`, a block scoped to `:root` and `[data-bs-theme='dark']` overrides
  `--bs-primary`, `--bs-primary-rgb`, `--bs-link-color(-rgb)`, `--bs-border-radius(-sm|-lg)`,
  `--bs-body-font-size` and table cell padding (`--bs-table-*` already has light-mode overrides
  at `base.html:594-603`; keep them working). Bootstrap 5.3 compiles button colours into
  `.btn-primary` itself, so also set `--bs-btn-bg`, `--bs-btn-border-color` and the hover/active
  pairs on `.btn-primary` and `.btn-outline-primary`.
- Values are the implementer's choice (the UI doc prescribes none): one accent that isn't the default
  Bootstrap blue, radii ≤ 6px, body 14px. Checks: ≥ 4.5:1 text contrast and visible focus rings
  in **both** themes. Light mode is checked as carefully as dark: the theme defaults to the OS
  setting (`base.html:11-13`).
- Don't restyle by editing Bootstrap's files, and don't move the existing inline `<style>` out of
  `base.html` (a pure refactor that would only widen the diff).

## 2. Shell — rows #13, #15, #12, #17

### 2.1 Grouped nav (#13)

Same links, same `url_for` targets, same `active` conditions, same order within a group. Add
non-link section labels (`<li class="sb-section">`), hidden in the compact sidebar state:

| Section | Items |
|---|---|
| *(none)* | Summary, Dashboards |
| Observe | Logs, Errors, Traces, Metrics, RUM |
| Infra | Kubernetes *(if `kubernetes_enabled`)*, Web Traffic |
| Security | CVE |
| Tools | Work Items, AI, Query *(if `query_enabled`)*, Reports |
| *(bottom)* | Settings |

Every section always has at least one unconditional item, so no label can be orphaned.
`syncActiveNavLinks` (`base.html:1180-1196`) keeps working because the links are unchanged.
No sub-pages in the nav: specs 03–10 reach their pages through tabs under Traces, Logs and
Metrics, and that stays.

### 2.2 Page header (#15)

`render_page_header` (`templates/_page_header_macros.html`) is used by 37 of 71 templates. Change
the macro only: it stops emitting `icon_text_class` (the coloured title icon), so all callers go
neutral without being edited. Titles keep their icon in the body colour. Layout stays
title-left, actions-right. Templates that don't use the macro are left alone: converting 34
templates is a separate job with no user-visible gain. Saved views: deferred (spec 11 §7).

### 2.3 Neutral numbers (#12)

`.stat-card` is used in `summary.html`, `ai.html` and `rum.html` (rule at `base.html:605`). The
number carries the colour as a utility class on the same element: on the Summary page logs are
`text-info`, spans `text-warning`, RUM `text-primary`, AI `text-success` (`summary.html:75-135`).
Remove the decorative colour class from stat-card numbers in those three templates. Keep a
colour only where a condition sets it: the errors card keeps `text-danger` when
`stats.errors > 0` and becomes neutral (not green) otherwise (`summary.html:90`). The spans
card's unconditional `text-warning` goes: amber must mean a warning. No CSS override with
`!important`. `ai.html` and `rum.html` are outside this spec set's core scope (README: APM,
logs, metrics); this is the whole of the change there.

### 2.4 Shared chart theme (#17)

Six templates call `echarts.init` (19 call sites). Three already go through
`SOBS.echartsTheme()` (`base.html:1640`), the rest pass `isDark ? 'dark' : null` or `null`.

- Kit: `echarts.registerTheme('sobs', …)` and `('sobs-dark', …)` — font, grid padding, axis
  line and split-line colours from `--bs-*` variables, the series palette from `--sobs-svc-*`.
  Registered lazily on first `chart()`/`echartsTheme()` call, because `echarts.min.js` is loaded
  per page, after the kit.
- `SOBS.echartsTheme()` returns `'sobs-dark'`/`'sobs'` (one line in `base.html`).
- Replace the remaining `isDark ? 'dark' : null` / `null` theme arguments in `traces.html`,
  `metrics_anomaly.html`, `web_traffic.html` and `query.html` with `SOBS.echartsTheme()`. Keep
  every other argument and option as is.
- Crosshair sync and drag-zoom on legacy pages: time-series charts on `/metrics/anomaly` and
  `/rum` only, via `SOBS.ui.chart`'s `group`/`connect`. Don't connect maps, pies or the trace
  waterfall. Drag-zoom there stays what it is today (`dataZoom` exists in `rum.html` and
  `metrics_anomaly.html:543`).

## 3. Legacy list pages — rows #5, #6–#9, #21

Templates: `logs.html`, `traces.html`. No handler change.

### 3.1 Rows (#6, #7, #8, #9)

| Row | Change |
|---|---|
| #6 | Add `sobs-rows` to both tables; timestamps get `data-ts-format="short"` (spec 11 §3.4). The timestamp column header keeps its sort link. **Confirm the two-line wrap in the running UI first**: 05 read it off an April 2026 screenshot, and the cell already renders `log.ts[:23]` in a 155px column (`logs.html:336,358`) |
| #7 | `/logs`: `<tr class="sobs-row" data-lvl="…">`; the level cell becomes plain muted text (`logs.html:359`). Map `SeverityText` to `data-lvl` in the template with the same groups the badge CSS uses (`base.html:573-577`): ERROR/FATAL/CRITICAL → `error`, WARN/WARNING → `warn`, INFO → `info`, DEBUG → `debug`, else `unset`. The `.badge-level-*` rules stay: the Query Statistics chips (`logs.html:209`) still use them |
| #7 live rows | Live mode builds rows in JS (`logs.html:687-693`). Mirror the same markup there, or live rows will look different from server rows, and call `SOBS.ui.init()` after inserting a row so its service dot gets its colour |
| #8 | `/traces` list and waterfall (`traces.html:626,762`): error → the word `Error` in the danger colour plus `data-lvl="error"` on the row; ok and unset → no badge. The filter form's status values don't change. This also removes a display bug: the template tests `span.status == 'UNSET'`, but the stored value is `STATUS_CODE_UNSET` (`traceStatusCode`, `otlp_ingest.go:219`), so unset spans render as a **green** `STATUS_CODE_UNSET` badge today. Test `'ERROR' in span.status` only |
| #9 | Service cells (`traces.html:603,751`, the `/logs` service cell): `<span class="sobs-svc" data-svc="…">` instead of the grey badge. The waterfall's bars keep their current colouring; colour-by-service for traces is spec 08's flame graph |

Not here: #10 (drop the trace-id column) and #11 (column chooser). They need the side panel,
which legacy pages don't get; they're in spec 11 for the explorers.

### 3.2 Empty state (#21)

`logs.html:423`: keep the text, add two links — "Search the last 24 hours" (a button with a new
`data-drp-preset="1440"` attribute; `date-range-picker.js` applies that preset's minutes to the
page's From/To inputs and submits the form, so there is no handler change) and "Clear filters" (`url_for('view_logs')`).

### 3.3 Relative time label (#5)

Legacy pages take `from_ts`/`to_ts`, not `range`, and their handlers aren't touched. So the
change is display only:

- The date-range trigger button (`logs.html:105`, `traces.html:75`) becomes a `.sobs-pill` that
  shows a label: when `to_ts` is empty or within 60 s of now and `to − from` equals one of the
  presets in `static/date-range-picker.js:11`, "Past 15 minutes"; else the absolute range; else
  "All time". Compute it in `date-range-picker.js`. The presets move from the dropdown to the
  top of the picker popover.
- `/logs`: the Live toggle and its status badge (`logs.html:37-55`) move into the same button
  group as the pill. **Move the tags, don't edit them.** The captured AI action manifest
  (`/api/ai/helper/actions/manifest`) is built by parsing the templates for tags with
  `data-ai-action-id` and reading their attributes, sorted by id
  (`helperActionManifestForPage`, `ai_helper_context.go`): position doesn't matter, attribute
  values do. `logs.html` has 2 such tags, `traces.html` 1, `base.html` 3. Keep every attribute
  of those opening tags byte-identical, and every `id`/`name` the live JS binds to.
- Other legacy pages (`/errors`, `/metrics*`, `/rum`) get the pill for free where they use the
  same trigger markup; don't convert pages that build their own time inputs.

ponytail: one global, server-side time parameter shared by all pages is not built. It would have
to live in `baseContext`, which changes every capture and collides with per-handler params
(spec 10's `env` trap). Revisit if users ask for the window to follow them across pages; a
`sessionStorage` copy in `date-range-picker.js` is the cheap version.

## 4. Command palette (PR 2) — row #14

- **Open:** Cmd/Ctrl+K anywhere; Esc closes. Ignore the shortcut while a Bootstrap modal is
  open. Bind the listener once on `document` (the kit script now lives in `base.html` and runs
  once, but guard anyway: `if (SOBS.ui._paletteBound) return`).
- **UI:** a Bootstrap modal created by JS on first use and appended to `<body>`: one input,
  one result list (`role="listbox"`, arrow keys, Enter navigates with `htmx.ajax`-free plain
  `location.assign`). No template markup, so no capture changes.
- **Sources:**
  1. Pages: the sidebar's `a.nav-link` elements, read from the DOM (so conditional items and
     future nav edits need no palette change).
  2. Sub-pages, dashboards and services: `GET /api/ui/palette` →
     `{"items":[{"group":"Dashboards","label":"…","url":"…"}, …]}`. Dashboards from
     `sobs_dashboards FINAL WHERE IsDeleted = 0` (≤ 200), services from
     `SELECT DISTINCT ServiceName FROM otel_traces WHERE Timestamp >= now() - INTERVAL 24 HOUR
     LIMIT 200` (linking to the spec 03 service page when `view_services` is registered, else
     `/traces?service=`), and a static Go list of sub-pages that exist
     (`endpointPaths` lookups for `view_trace_explore`, `view_log_explore`,
     `view_metrics_explorer`, `view_service_map`, …; skip names that aren't registered).
     Fetched on first open, cached in memory for the page's lifetime. A failed fetch leaves the
     nav pages working.
- **Match:** case-insensitive substring on the label, pages first. ponytail: no fuzzy ranking;
  add it when the list outgrows substring search.
- **Handler:** GET/HEAD only (405 otherwise), same auth as every other page route, never 500
  (an empty list on a chDB error), every URL built in Go with `url_for`-equivalent helpers and
  query-escaped. Monitors aren't a source: there is no monitor list page to link to
  (`/settings/notifications` is one page, and it's already in the nav under Settings).

## 5. Golden corpus: R4

- **Expected changed captures:** every captured case whose response is an HTML page rendered
  through `base.html`. Nothing else: no `/api/…` JSON case, no `/v1/…` ingest case, none of the
  6 `/static/…` cases, no `/mcp` case. `get__api_ai_helper_actions_manifest` must **not**
  change (§3.3 keeps the action roles).
- Before capturing, list the HTML cases from `go/testdata/manifest.json` and put the count in
  the PR description; after capturing, the replay diff must match that list exactly. A changed
  JSON case means an unintended edit.
- Review of a 100 %-of-pages diff by eye isn't possible. Instead: diff three cases fully
  (`get__logs`, `get__traces`, `get__`), and for the rest strip the `<head>` and `<nav>` blocks
  from old and new bodies and check the remainder is byte-identical except on `/logs*`,
  `/traces*`, `/ai*`, `/rum*`, `/metrics/anomaly*`, `/web-traffic*`, `/query*` (the pages §2.3,
  §2.4 and §3 edit). A ten-line script in the PR description is enough.
- Procedure and tooling: spec 00 "Golden corpus impact".
- `static/help/*.png` (April 2026, dark only, 11 nav items) are stale after this. Re-shoot them
  in the same PR or delete the ones no help page references.

## 6. Tests

- Template/handler tests that assert markup this spec changes (level badge in rows, status
  badge text, nav structure) are updated in PR 1. New assertions: `data-lvl` on log rows, no
  `STATUS_CODE_`-style or `OK` badge in span rows, the five section labels, every nav `href`
  from before is still present (a table of the 15 endpoints).
- A Go test that parses `logs.html` isn't needed for the live-row mirror; one Playwright case
  is: enable live mode against the e2e stack, wait for a row, assert it has `sobs-row` and a
  `data-lvl`.
- PR 2: `handleUIPalette` table tests with FakeDB (dashboards + services, empty store, chDB
  error → `{"items":[]}`, POST → 405), and one Playwright case (Ctrl+K, type "tra", Enter lands
  on `/traces`).
- `scripts/test-sobs-ui.js` gains a palette-filter case (pure function `filterItems(items, q)`).
- Coverage floor (`go/COVERAGE_FLOOR`) and `TestGoldenCorpus` (after the re-capture) pass.
- Manual: both themes, compact and full sidebar, hamburger mode (< `lg`), keyboard only.

## 7. Acceptance

1. Every page shows the new accent, tighter radii and denser type in light and dark; no page has
   unreadable text or an invisible focus ring.
2. The sidebar shows the same 15 links under five section labels; active highlighting works
   after boosted navigation; the compact sidebar shows no labels.
3. `/logs` and `/traces` rows are one line with a level stripe; OK spans carry no badge; live
   rows match server rows.
4. The time button reads "Past 15 minutes" after choosing that preset.
5. Cmd/Ctrl+K opens a palette that finds nav pages, dashboards and services.
6. The R4 re-capture changes HTML pages only, and the PR description's stripped-body check passes.
