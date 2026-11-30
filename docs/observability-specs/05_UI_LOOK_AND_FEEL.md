# 05 — UI look and feel: SObS now vs required

Time-boxed (30 min) review of the visual and interaction layer. Feature gaps live in
`03_GAP_MATRIX.md` and the specs; this file only covers how the UI looks and behaves.
Where an item depends on a planned spec, the spec is cited instead of re-specified.

The biggest gap is the explorer layout (logs/traces), not colour: SObS is stock Bootstrap
forms and tables; it must become a query bar + facet rail + histogram + side panel.

## Evidence limits

- **SObS**: read from the current templates plus `static/help/*.png`. Those screenshots are
  stale (April 2026, dark theme only, 11 nav items vs 15 today). The live UI was not opened
  in a browser.
- **Required patterns**: rows describe patterns, not tokens. No exact colour, font or
  pixel values are prescribed.

Sizes: S = CSS/template only, M = one page plus a handler or JS helper, L = new interaction
model.

## P0 — explorer layout

| # | SObS now | Required pattern | Change | Size | Spec |
|---|---|---|---|---|---|
| 1 | Collapsible "Filters" accordion with labelled form fields plus a separate SQL WHERE box (`templates/_filter_macros.html:1`, `templates/logs.html`) | One always-visible query bar, `key:value` syntax with autocomplete | Replace the accordion with a single-line query bar on top; keep SQL as an advanced toggle | M | 05/06 (kvquery); bar styling is new |
| 2 | Level/service counts hidden in the collapsed "Query Statistics" accordion (`templates/logs.html:166`) | Permanent left facet rail with checkboxes and counts | Move the stats into a left rail, always open, click to include/exclude | M | 05/06 |
| 3 | No volume chart above the logs or spans list | Stacked-by-status histogram above the list, drag to zoom time | Add a thin ECharts bar strip; brush sets From/To | M | 06 PR 2; traces is new |
| 4 | Row click navigates or expands inline; trace drilldown replaces the page (`templates/traces.html`) | Right side panel slides over the list, the list stays, Esc closes; "Open Full Page" gives a permalink | Bootstrap offcanvas for log and span detail, loaded via htmx | M | new (08 covers trace page content) |
| 5 | From/To absolute datetime inputs per page; presets exist but are hidden in a dropdown (`static/date-range-picker.js:11`) | One global time control top right, relative-first ("Past 15 minutes"), pause/play for live | Single time pill in the page header, same on every page, showing the relative label; fold the "Live mode" button and "Live off" badge into it | M | new |

## P1 — density and row styling

| # | SObS now | Required pattern | Change | Size |
|---|---|---|---|---|
| 6 | Timestamp wraps to two lines, tall rows (155px column, `templates/logs.html:336`) | One line per row, compact, monospace | Short time format (`Apr 02 04:10:23.960`), `white-space: nowrap`, less row padding | S |
| 7 | Solid Bootstrap badges for level (`templates/base.html:573`) | Thin coloured status stripe on the row's left edge, text uncoloured | Replace the level badge column with a 3px left border by level | S |
| 8 | Raw enum `STATUS_CODE_OK` as a green badge on every row | Only errors stand out; OK is quiet | Show `OK` / `Error`, colour only errors | S |
| 9 | Service as a grey pill | Service has a stable per-service colour, reused in flame graph and map | Hash the service name to a palette colour; dot + plain text | S |
| 10 | Truncated, underlined trace-ID link column | No ID column; the whole row opens the panel | Drop the column; row click opens the side panel (needs #4) | S |
| 11 | Fixed columns | Column chooser, add a column from any attribute | Options menu on the table, persisted in the URL | M |
| 12 | Summary KPI numbers each in a different colour (`.stat-card`) | Neutral numbers; colour only means status | One text colour, red/amber only on thresholds | S |

## P1 — global shell

| # | SObS now | Required pattern | Change | Size |
|---|---|---|---|---|
| 13 | Flat list of 15 nav items, no grouping (`templates/base.html:902-976`) | Nav grouped by product area (Infrastructure, APM, Logs, RUM, Dashboards, Monitors) with sub-pages | Group with section labels: Observe (Logs, Traces, Errors, Metrics, RUM), Infra (Kubernetes, Web Traffic), Security (CVE), Tools | S |
| 14 | No global search; the only global keydown handler is the sidebar Esc (`templates/base.html:1731`) | Cmd/Ctrl+K finds pages, dashboards, monitors | Command palette: static page list + dashboards + services | M |
| 15 | Page title `h4` with a coloured icon, different actions per page | Consistent header: title and saved views on the left, time + refresh on the right | One header macro layout everywhere (`templates/_page_header_macros.html`); drop coloured title icons | S |
| 16 | Stock Bootstrap: default blue primary, 6–10px radii, system font, no `--bs-*` overrides | Own brand accent, tighter radii, denser type | Small theme block overriding `--bs-primary`, radius, font size and table padding; check light mode too, since many users default to light | S |

## P2 — charts and dashboards

| # | SObS now | Required pattern | Change | Size |
|---|---|---|---|---|
| 17 | Each page calls `echarts.init` with its own options, no shared theme; `dataZoom`/`brush` only in `templates/rum.html` | Uniform chart look, hover crosshair synced across all charts on the page, drag to zoom sets the global time | One `echarts.registerTheme` + `echarts.connect` in base; a brush-to-zoom helper | M |
| 18 | Dashboard cards on a fixed `col-lg-6` grid (`templates/custom_dashboard_view.html:162`), three coloured icon buttons always visible | 12-column grid, drag/resize, widget actions on hover only | Hide widget buttons until hover; per-widget width setting first, drag/resize later | S, then L |
| 19 | No dashboard variables bar | Template variable dropdowns under the title | `env` / `service` selectors in the dashboard header | M (spec 10 provides env) |
| 20 | Trace drilldown: plain single-colour waterfall bars | Tabs Flame Graph / Span List / Waterfall / Map, colour by service, bottom tabs Span Info / Infrastructure / Logs | Already in spec 08; add colour-by-service and tabbed bottom panel styling | — |
| 21 | Empty state: icon + "No logs found" (`templates/logs.html:423`) | Empty state suggests widening the time range or clearing filters | Add "widen to 24h" and "clear filters" buttons | S |

## Suggested order

1. #6, #7, #8, #12, #13, #16 — CSS/template only, roughly a day, biggest visual shift per
   unit of effort.
2. #5, then #1–#4 together with specs 05/06 — those pages are rebuilt there anyway.
3. Everything else afterwards.

## Golden re-capture

Items #1–#5, #10 and #13 change captured pages or the nav, so they trigger a golden
re-capture under `04_IMPLEMENTATION_ROADMAP.md`. Batch them with an existing re-capture
rather than adding a new one.
