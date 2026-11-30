# 05 — UI look and feel: SObS now vs required

Time-boxed (30 min) review of the visual and interaction layer. Feature gaps live in
`03_GAP_MATRIX.md` and the specs; this file only covers how the UI looks and behaves.
Where an item depends on a planned spec, the spec is cited instead of re-specified.

The biggest gap is the explorer layout (logs/traces), not colour: SObS is stock Bootstrap
forms and tables; it must become a query bar + facet rail + histogram + side panel.

**Specs:** every row below is assigned in the "Spec" column to
[spec 11](specs/11_ui_kit_and_explorer_layout.md) (kit + new explorer pages, no re-capture),
[spec 12](specs/12_ui_shell_and_legacy_pages.md) (`base.html` + legacy pages, re-capture R4) or
[spec 13](specs/13_dashboard_layout_and_variables.md) (dashboards). Reviewed against the
templates on 2026-11-29; corrections from that review are marked *(reviewed)*.

## Evidence limits

- **SObS**: read from the current templates plus `static/help/*.png`. Those screenshots are
  stale (April 2026, dark theme only, 11 nav items vs 15 today). The live UI was not opened
  in a browser, in the original pass or in the review. Prompt 12 PR 1 step 1 makes the
  implementer confirm each row in a running UI first.
- **Required patterns**: rows describe patterns, not tokens. No exact colour, font or
  pixel values are prescribed.

Sizes: S = CSS/template only, M = one page plus a handler or JS helper, L = new interaction
model. **Size is coding effort only. It says nothing about the golden corpus**: `base.html`
keeps its CSS inline, so even an S change there rewrites every captured HTML page (see "Golden
re-capture" below).

## P0 — explorer layout

Rows #1–#4 land on the **new** `/logs/explore` and `/traces/explore` pages. Specs 05/06 add
those pages next to the legacy ones; they don't rebuild `logs.html` or `traces.html`, and the
legacy accordion and SQL WHERE box stay as they are *(reviewed)*.

| # | SObS now | Required pattern | Change | Size | Spec |
|---|---|---|---|---|---|
| 1 | Collapsible "Filters" accordion with labelled form fields plus a separate SQL WHERE box (`templates/_filter_macros.html:1`, `templates/logs.html`) | One always-visible query bar, `key:value` syntax with autocomplete | Single-line query bar on top of the explore pages; SQL stays on legacy `/logs` | M | 11 PR 2 (syntax: 05/06 kvquery) |
| 2 | Level/service counts hidden in the collapsed "Query Statistics" accordion (`templates/logs.html:166`) | Permanent left facet rail with checkboxes and counts | Always-open left rail, click to include/exclude. Links, not checkboxes, until `kvquery` can remove a term | M | 11 PR 2 (facets: 05 §3.3, 06 §3.4) |
| 3 | No volume chart above the logs or spans list | Stacked-by-status histogram above the list, drag to zoom time | Thin ECharts bar strip; drag sets From/To | M | 11 PR 2 (logs chart: 06 §3.2; traces strip needs 05 PR 3) |
| 4 | Row click navigates or expands inline; trace drilldown replaces the page (`templates/traces.html`) | Right side panel slides over the list, the list stays, Esc closes; "Open Full Page" gives a permalink | Bootstrap offcanvas for log and span detail. Span: fetched JSON (`detail=1`, spec 08) rendered client-side. Log: the row's own content, no request | M | 11 PR 3 |
| 5 | From/To absolute datetime inputs per page; presets exist but are hidden in a dropdown (`static/date-range-picker.js:11`) | One global time control top right, relative-first ("Past 15 minutes"), pause/play for live | Time pill in the page header showing the relative label. New pages: `range` links. Legacy pages: display only, same From/To params. The window stays per page (no global server-side parameter) | M | 11 PR 1 (new pages), 12 PR 1 (legacy) |

## P1 — density and row styling

| # | SObS now | Required pattern | Change | Size | Spec |
|---|---|---|---|---|---|
| 6 | Timestamp wraps to two lines, tall rows (155px column, `templates/logs.html:336`). *(reviewed)* Seen only in the stale screenshot; the cell renders `log.ts[:23]`. Confirm in the live UI | One line per row, compact, monospace | Short time format (`Apr 02 04:10:23.960`), `white-space: nowrap`, less row padding | S | 11 PR 2, 12 PR 1 |
| 7 | Solid Bootstrap badges for level (`templates/base.html:573`, used at `logs.html:359` and in the live-row JS at `logs.html:693`) | Thin coloured status stripe on the row's left edge, text uncoloured | Replace the level badge column with a 3px left border by level | S | 11 PR 2, 12 PR 1 |
| 8 | Raw enum `STATUS_CODE_OK` as a green badge on every row (`traces.html:626,762`). *(reviewed)* Unset spans also render green: the template compares with `'UNSET'`, the stored value is `STATUS_CODE_UNSET` | Only errors stand out; OK is quiet | Show `Error` only, colour only errors | S | 11 PR 2, 12 PR 1 |
| 9 | Service as a grey pill (`traces.html:603,751`) | Service has a stable per-service colour, reused in flame graph and map | Hash the service name to a palette colour; dot + plain text | S | 11 PR 1/4, 12 PR 1 |
| 10 | Truncated, underlined trace-ID link column (`traces.html:769`) | No ID column; the whole row opens the panel | Drop the column; row click opens the side panel (needs #4). Explorers only | S | 11 PR 3 |
| 11 | Fixed columns | Column chooser, add a column from any attribute | "Add as column" in the side panel over the existing `cols=` URL param (≤ 5). Explorers only | M | 11 PR 3 |
| 12 | Summary KPI numbers each in a different colour (`.stat-card`, `summary.html:75-135`: logs info-blue, spans amber, RUM primary, AI green; also `ai.html`, `rum.html`) | Neutral numbers; colour only means status | One text colour, red/amber only on thresholds | S | 12 PR 1 |

## P1 — global shell

| # | SObS now | Required pattern | Change | Size | Spec |
|---|---|---|---|---|---|
| 13 | Flat list of 15 nav items (2 conditional), no grouping (`templates/base.html:902-976`) | Nav grouped by product area with sub-pages | Section labels: Observe (Logs, Errors, Traces, Metrics, RUM), Infra (Kubernetes, Web Traffic), Security (CVE), Tools | S | 12 PR 1 |
| 14 | No global search; the only global keydown handler is the sidebar Esc (`templates/base.html:1731`) | Cmd/Ctrl+K finds pages, dashboards, monitors | Command palette: nav pages + dashboards + services. No monitors: there is no monitor list page | M | 12 PR 2 |
| 15 | Page title `h4` with a coloured icon, different actions per page (37 of 71 templates use the header macro) | Consistent header: title and saved views on the left, time + refresh on the right | Header macro drops the coloured icon (`templates/_page_header_macros.html`). Saved views deferred: nothing stores views yet | S | 12 PR 1 |
| 16 | Stock Bootstrap: default blue primary, 6–10px radii, system font. *(reviewed)* The only `--bs-*` overrides are light-mode table colours (`base.html:594-603`) | Own brand accent, tighter radii, denser type | Small theme block overriding `--bs-primary`, radius, font size and table padding; check light mode too, since the theme follows the OS setting | S | 12 PR 1 |

## P2 — charts and dashboards

| # | SObS now | Required pattern | Change | Size | Spec |
|---|---|---|---|---|---|
| 17 | Each page calls `echarts.init` with its own options (6 templates, 19 call sites). *(reviewed)* A shared `SOBS.echartsTheme()` exists (`base.html:1640`) but returns only `'dark'`/`null` and 3 of the 6 templates use it; `dataZoom` is in `rum.html` and `metrics_anomaly.html:543`, `brush` only in `rum.html` | Uniform chart look, hover crosshair synced across all charts on the page, drag to zoom sets the time window | One `echarts.registerTheme` + `echarts.connect` in the kit; a zoom-to-window helper | M | 11 PR 1 (helper), 12 PR 1 (legacy) |
| 18 | Dashboard cards on a fixed `col-lg-6` grid (`templates/custom_dashboard_view.html:162`), action buttons always visible | 12-column grid, drag/resize, widget actions on hover only | Hide widget buttons until hover; per-widget width setting. Drag/resize (L) not specced | S | 13 PR 1 |
| 19 | No dashboard variables bar | Template variable dropdowns under the title | `env` / `service` selectors in the dashboard header, builder charts only | M | 13 PR 2 (spec 10 provides env) |
| 20 | Trace drilldown: plain single-colour waterfall bars | Tabs Flame Graph / Span List / Waterfall / Map, colour by service, bottom tabs Span Info / Infrastructure / Logs | Already in spec 08; one stable colour per service across pages | — | 08; 11 PR 4 |
| 21 | Empty state: icon + "No logs found" (`templates/logs.html:423`) | Empty state suggests widening the time range or clearing filters | Add "widen to 24h" and "clear filters" links | S | 11 PR 2, 12 PR 1 |

## Suggested order

1. Spec 11 PR 1 (the kit). No re-capture, unblocks everything else.
2. Spec 11 PR 2–4 as specs 05, 06 and 08 land. Still no re-capture.
3. Spec 12 PR 1: all `base.html` and legacy-page rows (#5–#9, #12, #13, #15–#17, #21) in **one**
   re-capture, then spec 12 PR 2 (palette, no re-capture).
4. Spec 13 when someone asks for it; it joins whatever re-capture is open.

*(reviewed)* The earlier advice ("#6, #7, #8, #12, #13, #16 first, CSS/template only, roughly a
day") was right about effort and wrong about cost: each of those rows edits `base.html` or a
captured template.

## Golden re-capture

*(reviewed)* The earlier list (#1–#5, #10, #13) was wrong in both directions.

- **No re-capture:** #1–#4, #10, #11 and the new-page halves of #5, #9, #17, #21. They touch
  only uncaptured templates and new static files (spec 11).
- **Every captured HTML page changes:** anything in `base.html` — #13, #15 (macro output), #16,
  #17, loading the kit — plus the legacy-page rows #5–#9, #12, #21. One PR, re-capture **R4**
  (`04_IMPLEMENTATION_ROADMAP.md` §4), spec 12 §5.
- **Dashboard captures:** #18, #19 (spec 13), batched into an open re-capture.
