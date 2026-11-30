# Spec 11 — UI kit and explorer layout (uncaptured pages only)

Covers [05_UI_LOOK_AND_FEEL.md](../05_UI_LOOK_AND_FEEL.md) rows **#1–#5, #9–#11, #17, #20, #21**
as they apply to the pages specs 03–08 add. Priority **P0** (rows #1–#5), the rest P1/P2.
Effort M. Prompt: [prompts/11_ui_kit_and_explorer_layout.md](../prompts/11_ui_kit_and_explorer_layout.md).

This spec is a **styling and interaction layer**. It adds no query language, no new list, no new
facet logic: those are specs 05, 06 and 08, and where they already define a behaviour this spec
cites the section instead of redefining it. The legacy captured pages (`/logs`, `/traces`,
`base.html`) are spec 12.

## 0. Shape of the change

| PR | Content | Golden re-capture | Needs |
|---|---|---|---|
| **PR 1** | UI kit: `static/sobs-ui.css`, `static/sobs-ui.js`, `templates/_ui_macros.html`, `windowLinks`/`windowLabel` in `page_window.go`, one node check. Adopted by one uncaptured page if any is on main (PR 4 does the rest) | **None.** New static files are served by `/static/` and aren't captured (the 6 captured `/static/…` cases are `sobs-ansi.js` and `rum.*`). No captured template is edited | — (`page_window.go` is create-or-reuse) |
| **PR 2** | Explorer layout on `/logs/explore` and `/traces/explore`: query bar, facet rail, volume strip, compact rows, time pill, empty state | **None.** Both templates are new in specs 05/06 | per page: 06 PR 2, 05 PR 2. Traces strip: 05 PR 3 (degraded without it, §3.3) |
| **PR 3** | Row side panel (log + span), "add as column", drop the trace-id column | **None** | PR 2; span blocks degrade without 08 PR 2 (§4.2) |
| **PR 4** | Kit on the other new pages: time pill, synced charts, service colour on spec 03/04/07 pages and spec 08's flame graph | **None** | each target page's PR |

All zero-DDL. No new Go module, no new JS library (Bootstrap 5.3 offcanvas/dropdown, htmx and
ECharts 6 are already in `static/`).

**Why this is free of re-captures.** `base.html` holds its CSS inline (`<style>` at
`base.html:38`), so any edit there changes every captured HTML page. The kit therefore lives in
static files that each new page pulls in from its own `{% block content %}` (§2.1). Spec 12's
re-capture later moves the include into `base.html` and deletes the per-page calls.

## 1. Row coverage

| 05 row | Here | Already specified elsewhere (don't redo) |
|---|---|---|
| #1 query bar | PR 2: styling, placement, error display | Syntax, autocomplete datalist, cheat sheet: 05 §2, §3.4; 06 §2, §3.5. The SQL WHERE box stays on legacy `/logs` only |
| #2 facet rail | PR 2: rail layout and value styling | Facet list, counts, +/− links: 05 §3.3, 06 §3.4 |
| #3 volume strip | PR 2: traces strip; look of both strips | Logs chart and drag-select: 06 §3.2. Zoom JS: 05 §5.3 |
| #4 side panel | PR 3 | Span panel on `/traces/view`: 08 §5.2, §8. Trace page content: 08 |
| #5 time control | PR 1 macro, PR 2/4 adoption (pages using `pageWindow`) | Window semantics: 03 §3.5. Legacy pages: spec 12 |
| #9 service colour | PR 1 `SOBS.ui.svcIndex`, PR 2/4 adoption | 08 §3.3 `services` index order (§5 amends) |
| #10 no id column | PR 3 | — |
| #11 column chooser | PR 3, as "add as column" over the existing `cols=` param | `cols` (≤ 5 keys): 05 §3.2, 06 §3.3 |
| #17 chart sync | PR 1 `SOBS.ui.chart`, PR 2/4 adoption | Legacy pages: spec 12 |
| #20 trace tabs styling | PR 4 (colour-by-service only) | Tabs and panel content: 08 |
| #21 empty state | PR 1 macro, PR 2 adoption | Legacy `/logs`: spec 12 |

## 2. The kit (PR 1)

### 2.1 Loading

`templates/_ui_macros.html` macro `ui_assets()` emits

```html
<link rel="stylesheet" href="{{ url_for('static', filename='sobs-ui.css') }}">
<script src="{{ url_for('static', filename='sobs-ui.js') }}"></script>
```

A page calls it as the **first line of `{% block content %}`**, not in `<head>`: boosted
navigation swaps only `#mainContent` (`base.html:732`, `hx-select="#mainContent"`), so assets
outside it would be missing after a boosted link from a legacy page. A stylesheet `<link>` in
the body is valid HTML. The script therefore re-executes on every swap and must be idempotent:
definitions and listeners are guarded (`if (window.SOBS.ui) return;`).

**When `init()` runs.** The script tag sits *above* the rows it has to wire, so it can't call
`init()` inline. On first load the kit registers, once: `DOMContentLoaded` → `init()` (or runs
it at once when `document.readyState !== 'loading'`), and
`document.body.addEventListener('htmx:afterSettle', init)` — the same hook
`syncActiveNavLinks` uses (`base.html:1196`). That covers full loads, boosted swaps, and spec
12's move of the script into `base.html` with no further change. `init()` only touches elements
inside the current `#mainContent`. Code that inserts rows later (legacy live tail, spec 12
§3.1) calls `SOBS.ui.init()` after inserting.

### 2.2 `static/sobs-ui.css`

Every class is prefixed `sobs-`. Colours appear only in one token block (`:root` plus
`[data-bs-theme='dark']`); every rule below uses tokens or `--bs-*` variables. No rule targets a
bare Bootstrap class or element selector, so legacy pages that don't opt in look the same.

| Token / class | Purpose |
|---|---|
| `--sobs-lvl-error`, `-warn`, `-info`, `-debug`, `-unset` | status colours (stripe, strip series) |
| `--sobs-svc-0` … `--sobs-svc-11` | service palette. No red or amber: those mean status |
| `.sobs-rows` | table modifier: `white-space: nowrap` cells, reduced row padding, monospace time column, message cell `overflow: hidden; text-overflow: ellipsis; max-width: 0; width: 100%` |
| `.sobs-row[data-lvl]` | 3px left border in the level colour; row text stays uncoloured. `data-lvl` ∈ `error`, `warn`, `info`, `debug`, `unset` |
| `.sobs-svc` | service label: 8px dot coloured by `--svc`, then plain text |
| `.sobs-qbar` | query bar: single-line input, monospace, full width, submit on Enter |
| `.sobs-rail` | facet rail: fixed 240px column, sticky under the header, own scroll. Below `lg` it becomes a collapsed `<details>` above the list |
| `.sobs-pill` | time pill button |
| `.sobs-strip` | chart container, 90px high |
| `.sobs-hover-actions` | children hidden until the parent is hovered or has focus within (always visible on touch: `@media (hover: none)`) |

Exact values are the implementer's choice (the UI doc prescribes none), under these checks: text on
both themes ≥ 4.5:1 contrast, stripes and dots ≥ 3:1 against the row background, and the 12
service colours stay distinguishable in both themes. Status is never conveyed by colour alone:
error rows also carry the word (§3.4).

### 2.3 `static/sobs-ui.js` — `window.SOBS.ui`

| Function | Contract |
|---|---|
| `svcIndex(name)` | `''`/null → `-1`. Else FNV-1a 32-bit over the string's UTF-16 code units (`h = 0x811c9dc5; h ^= c; h = Math.imul(h, 0x01000193) >>> 0`), `% 12`. Pinned vectors: `api`→11, `checkout`→1, `frontend`→9, `db`→7, `a`→4, `payment-service`→7 |
| `svcColor(name)` | `SOBS.cssVar('--sobs-svc-' + i)`, or `--bs-secondary-color` for `-1` |
| `chart(el, opts)` | `echarts.init(el, SOBS.echartsTheme())` (the existing helper, `base.html:1640`), sets `inst.group = 'sobs-page'` and calls `echarts.connect('sobs-page')` so the hover crosshair is shared by every chart on the page, registers `dispose` through `SOBS.onElementCleanup(el, …)` (`base.html:766`), resizes on container resize. `opts.connect === false` opts out (graph and flame charts) |
| `zoomToWindow(inst)` | On `datazoom`, navigate to the current URL with `from_ts`/`to_ts` (ISO UTC) set and `range`/`offset` removed. This is spec 05 §5.3's inline JS moved to one place; pages that already inline it switch to the helper |
| `panel.open({title, body, permalink, returnFocus})` | One Bootstrap offcanvas (`offcanvas-end`, 480px, full width below `md`), created on first use **inside `#mainContent`** so a boosted swap removes it. `body` is a DOM node. Esc and the close button close it (Bootstrap default), focus returns to `returnFocus`. `permalink` renders an "Open full page" link |
| `init()` | Sets `--svc` on every `[data-svc]`, wires `[data-sobs-row]` (§4.1). Idempotent |

ponytail: one 12-colour palette for services; two services can share a colour. Raise the
palette size if users report confusion.

### 2.4 Macros (`templates/_ui_macros.html`)

Use only constructs the Jinja subset already runs (`_page_header_macros.html`,
`_filter_macros.html` are the reference).

- `ui_assets()` — §2.1.
- `time_pill(label, links, custom_from_id, custom_to_id)` — a dropdown button showing `label`
  ("Past 1 hour", or the absolute range when `from_ts`/`to_ts` are set). The menu lists
  `links` (label, url, active) and a "Custom range" entry that reveals the page's From/To
  inputs, which keep using `static/date-range-picker.js`. The pill is the **only** visible time
  control in the page header; it sits right-aligned in `render_page_header`'s `actions_html`.
- `query_bar(q, error, datalist_id, hidden)` — a GET form with the single `q` input
  (`list=datalist_id`), a search button and the compile error under it (`role="alert"`), plus
  the `hidden` name/value pairs the page needs to keep (`range`, `viz`, `cols`, …).
- `empty_state(title, links)` — icon, title, and up to two action links.

### 2.5 Go helpers (`go/cmd/sobs/page_window.go`, create or reuse)

```go
// windowLinks returns one link per allowed range, built from r's URL with `range` set and
// from_ts/to_ts/offset removed. Active marks the current range (none when from_ts/to_ts win).
func windowLinks(r *http.Request, current string) []windowLink // {Label, URL string; Active bool}

// windowLabel returns "Past 15 minutes" style text for a range, or
// "Nov 29 14:00 – 15:10 UTC" when the window came from from_ts/to_ts.
func windowLabel(rangeKey string, from, to time.Time, custom bool) string
```

Ranges are `pageWindow`'s (`15m|1h|4h|24h|7d`, spec 03 §3.5). **The window stays per handler.**
Nothing here reads a time parameter in `baseContext` or `base.html`: a global parameter would
change captured pages, the trap spec 10 §"No global handling" documents for `env`.

Not in the pill: a live/pause toggle. Live tail exists only on legacy `/logs` (`logs.html:37-55`);
spec 12 §3.3 moves that toggle next to the pill there. Deferred for the explorers (§7).

## 3. Explorer layout (PR 2)

Applies to `templates/logs_explore.html` and `templates/traces_explore.html`.

### 3.1 Page skeleton

```
title                                              [time pill] [refresh]
[ query bar ...................................................... ][⌕]
[ volume strip, 90px ............................................... ]
[ facet rail 240px ] [ list or viz .................................. ]
```

The query bar and rail are always visible (no accordion). Tab order: query bar, pill, rail,
list. The scope/viz/list toggles of 05 §3.2 and 06 §3.3 sit in one button row between the strip
and the list.

### 3.2 Facet rail

Restyle only. Each value is one line: the value text is the include link (05 §3.3's **+**),
the count is right-aligned, and the exclude link (**−**) is a `.sobs-hover-actions` icon with
an `aria-label`. A value whose `kvAppend` returned `ok=false` stays count-only, as 05 says.
ponytail: links, not checkboxes. A checkbox needs term removal, which `kvquery.go` has no API
for (05 §2.4); add `kvRemove` first if users ask to untick.

### 3.3 Volume strip

- **Logs:** spec 06 §3.2's chart, rendered through `SOBS.ui.chart` at `.sobs-strip` height,
  series colours from the `--sobs-lvl-*` tokens (read with `SOBS.cssVar`), zoom through
  `SOBS.ui.zoomToWindow`.
- **Traces:** stacked bars by span status over the current `q`/`scope`/window. This is exactly
  spec 05 §5.2's timeseries with `group=status`, `measure=count` (the builder takes one
  allowlisted measure and one group; `status` is groupable): call the same Go builder with
  those fixed values, zero-filled. Series `error` uses `--sobs-lvl-error`; `ok` and `unset` use
  the muted token. If 05 PR 3 hasn't merged, ship the traces page **without** a strip and say
  so in the PR; don't write a second builder.

### 3.4 Rows

- `<table class="… sobs-rows">`, each `<tr class="sobs-row" data-lvl="…">`.
- Time: one line, `Nov 29 04:10:23.960`. Timestamps are rewritten client-side by
  `static/sobs-timezone.js` (`.sobs-tz-ts`, `data-utc-ts`); add an opt-in
  `data-ts-format="short"` there rather than formatting in Go, so the display timezone keeps
  working. Elements without the attribute render exactly as today.
- Level/status column: logs show the 06 status label as plain muted text; the colour is the
  stripe. Spans show nothing for ok/unset and the word `Error` for errors (`data-lvl="error"`).
  The raw `STATUS_CODE_*` enum is never shown.
- Service: `<span class="sobs-svc" data-svc="{{ svc }}">{{ svc }}</span>`.

### 3.5 Empty state

`empty_state("No logs match", links)` with links precomputed in Go: "Search the last 24 hours"
(`range=24h`, shown when the window is shorter) and "Clear the query" (shown when `q` isn't
empty).

## 4. Side panel and columns (PR 3)

### 4.1 Row wiring

A row carries `data-sobs-row`, `tabindex="0"` and `role="button"`. Click or Enter/Space opens
the panel. Ignore the event when it started in an `a`, `button`, `input`, `summary` or `label`,
or when the user has a text selection (so copying from a row still works). The list stays in
place behind the panel.

### 4.2 Content

- **Log row:** no request. Spec 06 §3.3 already renders the full `Body` and the sorted
  attributes into the row inside `<details>`; `init()` moves a clone of that content into the
  panel. Without JS the `<details>` still work: `.sobs-rows` exempts an open one
  (`details[open]` in the message cell wraps normally and isn't clipped). Permalink: the row's **context** link (06 §3.3).
- **Span row:** fetch `/api/traces/span/<span_id>?trace_id=…&detail=1` and render it with the
  shared renderer in `static/sobs-span-detail.js` (spec 08 §10; create or reuse, see roadmap §3).
  Before 08 PR 2 the endpoint ignores `detail` and the panel shows the raw span only: degraded,
  no code change later. Permalink: `/traces/view?trace_id=…&span=…` when 08 PR 1 has merged,
  else `url_for('view_traces', trace_id=…)`. A failed fetch shows the error text in the panel.

Every string from the payload is escaped (`textContent`, never `innerHTML` with data).

### 4.3 Add as column

Each attribute line in the panel has an "add as column" button. It navigates to the current URL
with the key appended to `cols` (`URLSearchParams`; drop `offset`). The server already validates
`cols` (`KEYCHARS`, ≤ 5). At 5 columns the buttons are disabled with a tooltip. Each extra
column header gets a remove link (URL precomputed in Go). The column set lives in the URL only.

### 4.4 Drop the id column

On `list=spans` and `list=traces` the truncated trace-id link column goes away: the row opens
the panel, the panel carries the id with a copy button and the permalink.

## 5. Kit on the other new pages (PR 4)

One small change per page, each only when that page exists on main:

| Page | Change |
|---|---|
| spec 03 `services.html`, `service.html`; spec 04 `metrics_explorer.html`; spec 07 `service_map.html` | `ui_assets()`, `time_pill` in the header instead of the range select, charts through `SOBS.ui.chart` + `zoomToWindow`, `.sobs-svc` for service names |
| spec 07 map, spec 08 flame graph and service breakdown bar | Service colour from `SOBS.ui.svcColor(name)` instead of the index into the sorted `services` list (08 §3.3), so a service has the same colour on every page. The payload doesn't change |
| spec 08 `trace_view.html` | Its side panel becomes `SOBS.ui.panel` |

## 6. Tests

- `scripts/test-sobs-ui.js` (plain `node`, `node:assert`, no framework): loads
  `static/sobs-ui.js` with a stub `window`, asserts the §2.3 `svcIndex` vectors, `-1` for empty,
  and that loading the file twice keeps one `SOBS.ui` object. Add `"test:ui": "node
  scripts/test-sobs-ui.js"` to `package.json` and one step next to `npm run typecheck:rum` in
  `.github/workflows/ci.yml`.
- Go: table tests for `windowLinks` (keeps other params, drops `from_ts`/`to_ts`/`offset`,
  active flag, no active when custom) and `windowLabel`.
- Handler tests (existing pattern of specs 05/06): render the real template and assert the
  query bar, rail, `data-lvl`, `data-svc`, the absence of `STATUS_CODE_` and of the trace-id
  column, and the empty-state links.
- `git diff --stat main -- templates/` lists only uncaptured templates;
  `TestGoldenCorpus` passes **without** re-capture.
- One Playwright case in `e2e/` (the repo already runs Playwright): open `/logs/explore`, click a
  row, the panel is visible, Esc closes it and focus is back on the row.
- Manual: light and dark, 1440px and 390px wide, keyboard only.

## 7. Deferred

- Live tail / pause in the pill on the explorers. Needs a streaming or polling list; today only
  legacy `/logs` has it.
- Facet checkboxes with untick (`kvRemove`).
- "Filter by this value" from a panel attribute. Needs `kvTerm` quoting client-side or a small
  endpoint; the facet rail and `cols` cover the common path.
- Saved views in the header (05 row #15 mentions them; no spec stores views yet).

## 8. Acceptance

1. `/logs/explore` and `/traces/explore` show an always-visible query bar, a left facet rail, a
   volume strip (traces: when 05 PR 3 is in) and one-line rows with a level stripe.
2. Clicking a row opens a right panel over the list; Esc closes it; "Open full page" works.
3. "Add as column" adds a `cols` key and the column appears after reload of the same URL.
4. A service has the same colour on the explorers, the map and the flame graph.
5. Hovering one chart shows the crosshair on the others on that page; drag-zoom sets the window.
6. The golden replay passes with no re-capture.
