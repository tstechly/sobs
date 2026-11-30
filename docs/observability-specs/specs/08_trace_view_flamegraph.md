# Spec 08 — Trace view: flame graph, span list, per-trace map, span info

Covers gap rows **T10** (flame graph, span list summary with % exec time, in-trace span search)
and **T11** (span info: error message + stack trace from `exception` events, SQL formatting),
plus the per-trace "trace map" item of requirement §A2 that spec 07 deferred here. Priority **P1**
(T11 P2). Effort M.

Requirements: `01_REQUIREMENTS.md` §A4 and the last `[must]` item of §A2. SOBS
today: `/traces?trace_id=` renders a waterfall (`buildTraceDetail`,
`go/cmd/sobs/handlers_pages_traces_detail.go:378`; `templates/traces.html:255-809`). A span
row's "raw" button lazily loads masked JSON from `GET /api/traces/span/<span_id>`
(`handleApiRawSpan`, `go/cmd/sobs/handlers_pathparam.go:107-183`, 32 KB display cap). There is
no flame graph, no exec-time summary, no in-trace search, and no per-trace map, and span events
are never stored (T18).

## 0. Shape of the change

| PR | Content | Golden re-capture | Depends on |
|---|---|---|---|
| **PR 1** | New page `/traces/view?trace_id=`: header with service breakdown, **Flame graph** tab (default), **Span list** tab, **Map** tab, Waterfall and Logs links, side panel showing the existing raw-span JSON | **None.** New sub-path of `/traces`, endpoint `view_traces` (spec 03 §2 trick). `go/testdata/manifest.json` has only `/traces` and `/traces/help` under `/traces` | Nothing. Map's inferred nodes use `peer_rules.go` (§7.3; create or reuse). HTTP inferred nodes need T18 |
| **PR 2** | `detail=1` on `/api/traces/span/<id>`: events, links, error summary, formatted SQL. The PR 1 side panel renders them | **None.** Opt-in parameter: none of the 4 captured raw-span cases (`get__api_traces_span_abc`, `get__api_traces_span_seeded`, `get__api_traces_span__truncated`, `get__api_traces_span__blank`) sends `detail`, and the non-detail path keeps its SQL text and payload | Events and links need spec 02 PR A (T18). Error summary from span attributes / `StatusMessage` and SQL formatting work today |
| **PR 3** | In-trace search `q` (`key:value` + free text) with highlight and step-through | **None** | Spec 05 PR 1 (`compileKV`, `traceKVProfile`) |
| **PR 4** (batched) | "Flame graph" button in the captured trace-detail header; the waterfall's raw-span panel uses `detail=1`; AI action entry | **Yes**, joins spec 03 §9 (§10 lists the cases) | PR 1, PR 2 |

All zero-DDL. Reads `otel_traces` and `otel_logs` only.

**Shared UI kit.** If [spec 11](11_ui_kit_and_explorer_layout.md) PR 1 has merged, colour
services with `SOBS.ui.svcColor(name)` (same colour on every page) instead of the `services`
index, and use `SOBS.ui.panel` for the side panel. Otherwise build as written; spec 11 PR 4
converts it.

**Why a new page instead of editing the waterfall.** The waterfall is on 11 captured pages and
`buildTraceDetail` runs about 9 queries (errors, logs, anomaly state, raw windows, metric
context) that the flame view doesn't need. The waterfall is one of several required
views (§A4). The waterfall stays at `/traces?trace_id=` and becomes the "Waterfall ↗" tab link.
**Don't modify `buildTraceDetail` or `traces.html` in PRs 1–3.**

## 1. Requirements `[must]` coverage

| Requirement (§A4 unless noted) | This spec | Notes / deviations |
|---|---|---|
| Flame graph (default view), zoom/pan/minimap | ✅ PR 1 | ECharts `custom` series; `dataZoom` inside (wheel zoom, drag pan) + slider as the minimap stand-in. "Zoom to span" in the side panel |
| Group/colour by service/host | ✅ PR 1 | Colour by service (default), host or pod; client-side select |
| "% Exec Time" display, Errors checkbox | ✅ PR 1 | Exec time is a **SOBS definition** (§4): the requirements name the columns but don't define them |
| Waterfall | ✅ exists | Linked as a tab |
| Span list grouped by service/resource, sort by spans / avg duration / exec time / % exec time | ✅ PR 1 | Client-side column sort |
| In-trace search: free text, `key:value`, ranges, errors only | ✅ PR 3 (search), PR 1 (errors checkbox) | Spec 05 grammar. Free text also matches `ServiceName` (§9), as required. Spec 05 supports `*` wildcards, which in-trace search doesn't require; a superset, kept |
| Span info: all tags | ✅ PR 1 | Existing masked raw-span JSON |
| Span info: error message + stack trace, SQL markup | ✅ PR 2 | Stack from `exception` events after T18; from span attributes before. SQL = line breaks before clauses, no highlighting |
| Span info: click tag → add to query | ❌ deferred | JS would need spec 05's quoting rules (§15) |
| Trace header: root service/resource, duration, start, permalink | ✅ PR 1 | |
| Logs tab | ✅ link to `/logs?trace_id=` + per-span log count in the tooltip and panel | Flame-graph log markers deferred |
| §A2 per-trace map: services, % exec time per node, errors red | ✅ PR 1 Map tab | Red node border = error on an entry span; red edge = error on the exit span. **No node duplication to break cycles** (A→B→A shows two edges) |
| `[optional]` focus on subtree, span links tab, >100 MB trace preview | 🟡 zoom-to-span only; links listed in PR 2 (after T18); traces over 5000 spans render the first 5000 with a badge | |

## 2. Route and page (PR 1)

`GET /traces/view?trace_id=<id>[&tab=flame|spans|map][&span=<span_id>]`.

- Handler `handleViewTraceView` in `go/cmd/sobs/handlers_trace_view.go` (new). Render with
  `s.renderPageReq(w, r, "trace_view.html", "view_traces", ctx)` so the Traces nav item is
  highlighted with no `base.html` change (spec 03 §2).
- Register `endpointPaths["view_trace_view"] = "/traces/view"` in `urlmap_native.go` (create or
  reuse from spec 03). `s.route("/traces/view", s.handleViewTraceView)` next to `/traces` in
  `server.go`. New exact routes aren't in `rawRouteAllow`, so non-GET/HEAD → 405 with
  `Allow: GET, HEAD` in the handler.
- `trace_id`: `strings.TrimSpace`, max 128 chars, passed as a `?` arg as is (the waterfall does
  the same; OTLP ids are already lower-case hex, `otlpHexID`). Empty → render a small form asking
  for a trace id. No spans → "Trace not found" (HTTP 200). chDB error → `error_msg`, never 500.
- `tab` selects the initially visible tab (unknown → `flame`); switching tabs is client-side
  because one payload feeds all three. `span` pre-opens the side panel (span permalink).
- Don't add `trace_view.html` to `aiActionPageTemplates` (captured AI action manifest) until
  PR 4.

**Layout.** Header card, then tabs `Flame graph | Span list | Map | Waterfall ↗ | Logs ↗`
(Waterfall → `url_for('view_traces', trace_id=…)`, Logs → `url_for('view_logs', trace_id=…)`,
same link shape as `traces.html:648`), then the tab body with a right-hand side panel (Bootstrap
offcanvas or a `col-lg-4`) for the selected span.

**Header.** Root service and resource (the earliest span with `ParentSpanId = ''`, else the
earliest span), start time, duration (max end − min start), span count (`total_spans`, plus a
"first 5000 shown" badge when truncated), error span count, services count, a copy-permalink
button, and a **service breakdown bar**: one CSS-width segment per service by % exec time
(§4), coloured with the flame palette, with a legend. No chart library needed.

## 3. Data (PR 1)

### 3.1 Queries

Q1, spans (one full scan by `TraceId`, the same cost as the waterfall's detail query):

```sql
SELECT Timestamp, SpanId, ParentSpanId, SpanName, ServiceName, SpanKind, StatusCode,
       toUnixTimestamp64Nano(Timestamp) AS start_ns, Duration, SpanAttributes
FROM otel_traces
WHERE TraceId = ?
ORDER BY Timestamp ASC, SpanId ASC
LIMIT ?                                    -- traceDetailHardCap + 1 = 5001
```

- `start_ns` is exact. Don't use `tsStrToEpochMs` (`handlers_incident.go:429`); it truncates to
  microseconds. `start_ns` (Int64) and `Duration` (UInt64) are ns and arrive as JSON strings;
  read both with `spanInt64` (`handlers_pathparam.go`). FakeDB fixtures must supply them as
  strings, because a float64 loses ns. The alias `start_ns` isn't an `otel_traces` column
  (spec 03 §4 alias rule).
- If 5001 rows come back, keep 5000, set `truncated`, and only then run
  `SELECT count() AS c FROM otel_traces WHERE TraceId = ?` for the header total. Untruncated
  traces cost one scan, not two.

Q2, log counts per span. Copy the waterfall's SQL text (don't refactor `buildTraceDetail` to
share it): `SELECT SpanId, count() AS cnt FROM otel_logs WHERE TraceId=? AND SpanId!='' GROUP BY
SpanId`. A Q2 error only drops the counts.

### 3.2 Per-span model (Go, pure)

1. **Dedupe by `SpanId`**, keeping the first row in Q1 order (duplicate exports exist; spec 07
   §6 tests one). Do this before anything else, or a duplicated child counts twice in exec time
   and the map.
2. **Order and depth.** Blank `ParentSpanId` when it equals the span's own `SpanId` (a
   self-parent would never be emitted by the tree walk). Build span maps with `ts` (the
   `Timestamp` string), `span_id`, `parent_span_id` and call the existing pure `buildSpanTree`
   (`:33`) for DFS order, `depth` and `has_children`. Don't modify it. **Build every later number
   from the tree's output**, not from the Q1 rows: spans in a parent cycle (A→B→A) are never
   emitted by `buildSpanTree`, and they must be dropped consistently everywhere (count them in a
   "N spans in parent cycles not shown" note). A span whose parent isn't in the fetched set is a
   root; it's an **orphan** if its `ParentSpanId != ''`.
3. **err** = `strings.Contains(strings.ToUpper(StatusCode), "ERROR")`, mirroring the waterfall
   template's `'ERROR' in span.status`.
4. **host** = `attrGet(attrs, "host.name", "k8s.node.name")`, **pod** =
   `attrGet(attrs, "k8s.pod.name", "pod")`, **http** = `attrGet(attrs, "http.status_code",
   "http.response.status_code")` (same helper and pairs as `buildTraceDetail`).
5. **self_ns** (§4), **row** (§5), **peer** key (§7.3).

### 3.3 Payload contract

One `{{ payload | tojson }}` in the template. `tojson` is HTML-safe (`<` → `<`,
`go/internal/render/eval.go:1308-1315`), so span names can't break out of the script tag.

```text
{
  "trace_id": "...", "start_ts": "<Timestamp string of the earliest span>",
  "total_ns": <int>, "truncated": <bool>, "total_spans": <int>,
  "services": ["a", "b", ...],                  // sorted; index = colour index
  "spans": [ { "id", "pid", "name", "svc", "kind", "err", "s", "d", "self", "row",
               "depth", "host", "pod", "http", "logs", "node" } ],
  "service_breakdown": [ { "svc", "self_ns", "pct" } ],
  "span_list": [ ... §6 rows ... ],
  "map": { "nodes": [ ... ], "edges": [ ... ] },
  "urls": { "raw_span": url_for('api_raw_span', span_id=''), "waterfall": ..., "logs": ... }
}
```

- **`s` = start offset in ns from the trace start, `d` = duration ns.** Never send absolute ns:
  epoch ns (~1.7e18) exceed 2^53, so JS would round them. Offsets stay exact for traces up to
  ~104 days. Test: no number in the payload exceeds 2^53.
- **Same exposure as the waterfall.** The waterfall prints span names, services and HTTP URLs
  unescaped by masking. This payload carries no attribute beyond host, pod, HTTP status and the
  peer key (spec 07 shows peer keys on `/traces/map` too). All other attributes reach the browser
  only through the masked raw-span API.
- URLs are precomputed in Go (JS can't call `url_for`).

## 4. Exec time (SOBS definition)

The requirements list `EXEC TIME` and `% EXEC TIME` columns but do not define them. SOBS defines
them like Apdex in spec 03, as an explicit choice:

- **self(x)** = `d(x) − |⋃ (child intervals ∩ [x.start, x.end))|`, clamped at 0. Children are
  fetched spans whose `ParentSpanId = x.SpanId`. Child intervals are clipped to the parent, so
  async children that outlive the parent and clock-skewed children that start early only count
  for the overlap. Computed in integer ns from `start_ns` and raw `Duration`, never from rounded
  ms.
- **% exec time** = `self(group) / Σ self(all fetched spans) × 100`. The denominator is the sum
  of self times, **not** the trace's wall-clock duration: concurrent children each keep their
  own self time, so the sum can exceed wall time. This keeps every breakdown summing to 100 %.
- **Service exec time** = Σ self over the service's spans; the same for (service, resource).
- **Truncated traces** (over 5000 spans): missing children inflate their parents' self time.
  Every exec-time number gets a `≈` prefix and the header badge explains why. Inferred map nodes
  are suppressed (§7.3). Nothing is hidden otherwise.

Test vectors (ns; P is the parent):

| # | Spans | Expected |
|---|---|---|
| 1 | P [0,100), A [10,30), B [20,50) children of P | union [10,50) = 40 → self P = 60, A = 20, B = 30; Σ = 110; P = 54.55 % |
| 2 | P [0,100), C [90,150) | clipped [90,100) → P = 90, C = 60 |
| 3 | P [0,100), D [−5,20) (skew) | clipped [0,20) → P = 80, D = 25 |
| 4 | P [0,100), Z [50,50) | Z = 0, P = 100 |
| 5 | Orphan O [0,10) with a missing parent | root, self 10 |
| 6 | P [0,100) and A [10,30) exported twice | dedupe first → P = 80, A = 20, Σ = 100 (Σ = 120 without dedupe) |
| 7 | P [0,100), A [0,100), B [0,100) children of P | P = 0, A = 100, B = 100; Σ = 200 > wall time 100; A and B 50 % each |
| 8 | S with `ParentSpanId = SpanId` [0,10) | treated as a root (self-parent blanked), self 10 |

Upgrade path (not now): "split time among concurrent spans" if users find the sum
of self times confusing. ponytail: exclusive time is standard (it's what most trace UIs call
self time) and needs no sweep line.

## 5. Flame graph (PR 1)

### 5.1 Rows (`flameRows`, Go, pure)

Rule: a span's row is greater than its parent's row, and spans in the same row never overlap in
time. Walk spans in `buildSpanTree` order. `minRow` = parent's row + 1, or 0 for a root. Pick the
smallest `r ≥ minRow` where `[s, s+max(d,1))` overlaps no interval already in row `r` (half-open:
`a.s < b.e && b.s < a.e`). Zero-duration spans count as 1 ns wide so two of them at the same
instant don't land on top of each other. ponytail: linear scan of each row's intervals, about
25 M comparisons at the 5000-span cap; keep per-row end-sorted slices if that ever shows in a
profile.

| # | Spans (start, end) | Expected rows |
|---|---|---|
| 1 | R [0,100) → A [10,90) → B [20,30) | 0, 1, 2 |
| 2 | R [0,100); A [10,50), B [30,80) children of R; E [35,40) child of B | A 1, B 2, E 3 |
| 3 | R [0,100); A [10,20), B [20,30) children of R | A 1, B 1 (touching isn't overlap) |
| 4 | R1 [0,100) with child A [10,90); orphan R2 [50,60) after R1's subtree | R1 0, A 1, R2 2 |
| 5 | R [0,100); Z1, Z2 [50,50) children of R | Z1 1, Z2 2 |

### 5.2 Rendering (template JS)

- ECharts `custom` series (`static/echarts.min.js` is the 6.0.0 full build). `renderItem` draws a
  rect from `s` to `s+d` (min 1 px wide) at `row`, row height 18 px. Label = span name, truncated
  to the rect (`overflow: 'truncate'`), hidden under ~30 px.
- x axis in ms (`s/1e6`) relative to trace start. y axis inverted, rows 0..maxRow. Chart height =
  `(maxRow+1) × 18 + 60` px, inside a scrolling container capped at 70vh.
- Data item = `[startMs, endMs, row, spanIndex]` with `encode: {x: [0, 1], y: 2}`, and
  `dataZoom: [{type:'inside', xAxisIndex:0, filterMode:'weakFilter'}, {type:'slider',
  xAxisIndex:0, filterMode:'weakFilter'}]`. `weakFilter` keeps spans that cross the window edge
  **only because** both the start and end dimensions are encoded on x. `spanIndex` points into
  `payload.spans` for name, colour and tooltip.
- Colour by `service` (index into `services`), `host` or `pod` (the select; missing value → grey).
  Theme-aware as in `metrics_anomaly.html`. Error spans get a 2 px red border and a `!` prefix.
- **Errors checkbox**: non-error spans drop to 0.25 opacity.
- Tooltip: name, service, kind, duration, self time and % exec time, HTTP status, log count.
- Click → side panel: fetch `urls.raw_span + id + '?trace_id=' + trace_id` (PR 2 adds
  `&detail=1`), render it as the waterfall does (escape every string; copy `_escHtml`,
  `traces.html:1035`). The panel has "Zoom to span" (dispatch `dataZoom` to the span bounds) and
  "Open in waterfall". `history.replaceState` writes `span=<id>`.

## 6. Span list tab (PR 1)

Rows grouped by service, then resource (`SpanName`): service, resource, spans, avg duration,
total duration, exec time, % exec time. One service subtotal row per service. Server-computed,
default sort % exec time desc. Header click sorts client-side on `data-v` numbers (about 20
lines of JS; no library). Search (PR 3) doesn't filter this tab: search
lives in the flame graph and waterfall.

## 7. Map tab (PR 1)

### 7.1 Nodes and attribution

- One node per service in the trace (`svc:<name>`) plus `(unknown)` when an orphan exists, plus
  inferred nodes (§7.3).
- Each span is attributed to exactly one node: its inferred node if it has one, else its
  service. Node % exec time = Σ self of its spans / Σ self of all spans. So a leaf DB client
  span's time counts for `db:postgresql/orders`, not for its service. **The header bar
  (§2) is by `ServiceName` only**, so the two can differ; the Map
  tab says so in one line.
- Red border: the service has an error on an **entry span** (a span whose parent is missing or
  belongs to another service). Inferred nodes use a different symbol and a dashed border.

### 7.2 Edges

- Service edge: span `c` with parent `p` in the fetched set and `p.svc ≠ c.svc` → edge
  `p.svc → c.svc`, calls += 1, errors += 1 if `c` is an error (callee side, as spec 07 §3.2).
- Orphan: `ParentSpanId ≠ ''` and the parent isn't fetched → `(unknown) → c.svc`. Roots with
  `ParentSpanId = ''` get no edge.
- Inferred edge: `c.svc → peer node`. Red when that exit span is an error.
- Label: calls and total duration. ECharts `graph`, `layout: 'force'`, `roam: true`, arrows, as
  spec 07 §2. Click a node → switch to the Flame graph tab with that node's spans highlighted
  (other spans 0.25 opacity, same mechanism as the Errors checkbox).

### 7.3 Inferred nodes

A span gets a peer key when it has **no child in the fetched set**, `SpanKind NOT IN
('SERVER','CONSUMER')`, and `peerKeyGo(attrs, kind)` returns non-empty (spec 07 §3.3 rule table:
`peer:`, `db:`, `queue:`, `llm:`, and `http:` only for CLIENT/PRODUCER, so after T18). `peer:<v>`
merges into `svc:<v>` when `<v>` is a service in this trace. When the trace is truncated, skip
inferred nodes and show "inferred dependencies hidden: trace truncated", because leaf detection
is wrong when children are missing.

**One home for the rule table: `go/cmd/sobs/peer_rules.go`** (`peerRules`, `peerKeySQL`,
`peerKeyGo`). Whichever of spec 07 PR 1 and this PR lands first creates it; the other imports
it. Spec 07 §5 is amended to the same file.

## 8. Span detail, `detail=1` (PR 2)

`GET /api/traces/span/<span_id>?trace_id=…&detail=1`. When `detail` isn't `"1"` nothing changes:
the existing SELECT text (FakeDB tests match SQL text), the `span`/`raw`/`truncated` payload, and
the 32 KB `raw` cap logic all stay as they are.

With `detail=1`, after the existing found-span path, run a **second** query:

```sql
SELECT Events.Timestamp AS ev_ts, Events.Name AS ev_name, Events.Attributes AS ev_attrs,
       Links.TraceId AS ln_trace, Links.SpanId AS ln_span, Links.Attributes AS ln_attrs
FROM otel_traces
WHERE SpanId = ? [AND TraceId = ?]
ORDER BY Timestamp DESC LIMIT 1
```

**Unverified.** How `Array(Map)` decodes through `rowMaps` and whether the rows written by
spec 02 PR A read back this way depends on the insert shape PR A picks (spec 02 §A3). The chdb
test (§12) decides; adjust the SELECT to what passes.

Build a `detail` object and add it to the response next to `span`, `raw`, `truncated`:

- **Types that survive masking.** `maskPayloadJSON` only descends into `*jsonenc.Object` and
  `[]any`; `redactScalar` replaces a `chDateTime`, a Go map, a typed slice (`[]string`,
  `[]map…`) or any other unknown type with the mask string (`output_mask.go:68-84,134-162`).
  So every object is an **ordered `*jsonenc.Object`**, every list is `[]any`, event `ts` is a
  plain `string` (format it; never pass a `chDateTime`), and flags are `bool`.
- **`events`**: up to 32 `{ts, name, attributes}`, `attributes` an ordered object with sorted
  keys. String values capped at 8 KB runes + `…`, except `exception.stacktrace` at 32 KB.
  `events_truncated` when more than 32.
- **`links`**: up to 32 `{trace_id, span_id, attributes, url}`, with `url` =
  `/traces/view?trace_id=` built in Go. `links_truncated`.
- **Masking order.** Build `events` and `links`, mask the whole `detail` object with
  `s.maskValueForOutput`, and **only then** derive `error` and `sql` from the masked events and
  masked span attributes. Get the latter by calling
  `s.maskValueForOutput(buildPayload(spanAttrs, resourceAttrs))` again inside the detail branch:
  the handler's own `maskedPayload` may already be the 512-char truncated one, and no existing
  line should move. Deriving from raw values would let a sensitive key's value escape under a
  new key name.
- **`error`** (each field: first non-empty wins):
  - `type`: first `exception` event's `exception.type` → span attribute `exception.type`.
  - `message`: event `exception.message` → attribute `exception.message` → `StatusMessage` →
    attribute `error.message`.
  - `stacktrace`: event `exception.stacktrace` → attribute `exception.stacktrace`, then
    `s.srcMap.demangleStack` (identity unless `SOBS_SOURCE_MAP_ENABLE`, `source_map.go:48`).
  - Omitted when all three are empty.
- **`sql`**: masked `db.query.text`, else `db.statement`; plus `sql_formatted = formatSQL(sql)`
  and `db_system` (`db.system.name` / `db.system`). Omitted when empty.
- The final `writeJSON(... maskPayloadForOutput(..., true))` masks again; that is idempotent.

**`formatSQL`** (`go/cmd/sobs/sql_format.go`, pure). One left-to-right scan that tracks quotes
(`'…'`, `"…"`, `` `…` ``), comments (`--` to end of line, `/* */`) and parenthesis depth:

- Outside quotes and comments, collapse whitespace runs to one space, **except** the newline
  that ends a `--` comment, which is kept (dropping it would pull the next clause into the
  comment).
- At depth 0, outside quotes and comments, replace the space before a clause keyword with `\n`.
  Clauses, **longest match first** so `DELETE FROM` and `LEFT JOIN` stay on one line:
  `[LEFT|RIGHT|INNER|FULL|CROSS] [OUTER] JOIN`, `JOIN`, `DELETE FROM`, `INSERT INTO`,
  `GROUP BY`, `ORDER BY`, `UNION ALL`, `UNION`, `SELECT`, `FROM`, `WHERE`, `HAVING`, `LIMIT`,
  `OFFSET`, `VALUES`, `UPDATE`, `SET`, `RETURNING`. Case-insensitive, whole words. **No newline
  at offset 0.**
- Invariant: **deleting all whitespace from input and output gives the same string**
  (`testing.F` seeds).

| Input | Output (`/` = newline) |
|---|---|
| `select a,b from t where x='from y' and z=1 order by a limit 5` | `select a,b` / `from t` / `where x='from y' and z=1` / `order by a` / `limit 5` |
| `SELECT * FROM (SELECT id FROM u) s WHERE s.id=1` | `SELECT *` / `FROM (SELECT id FROM u) s` / `WHERE s.id=1` |
| `SELECT 1 -- from here` | unchanged |
| `SELECT 1 -- c` / `FROM t` (newline inside) | `SELECT 1 -- c` / `FROM t` |
| `UPDATE t SET a=? WHERE id=?` | `UPDATE t` / `SET a=?` / `WHERE id=?` |
| `DELETE FROM t WHERE id=1` | `DELETE FROM t` / `WHERE id=1` |
| `select * from a left join b on a.id=b.id` | `select *` / `from a` / `left join b on a.id=b.id` |
| `select ****** from t` (masked) | `select ******` / `from t` |

**Panel rendering** (in `trace_view.html` for PR 2; shared with the waterfall in PR 4): an Error
block (type, message, `<pre>` stack with the existing copy button pattern,
`window.SOBS.initCopyStackButtons`), an SQL block (`<pre>`), an Events table (offset from span
start, name, collapsible attributes), Links with their URLs, then the existing raw JSON. Every
string is escaped. Before T18 `events`/`links` are empty and the blocks are hidden.

## 9. In-trace search (PR 3)

- `q` param, compiled with spec 05's `compileKV(q, traceViewKVProfile)`. `traceViewKVProfile` is
  a copy of `traceKVProfile` with `ServiceName` added to `FreeText`, because in-trace
  free text must match service, resource and operation name (requirement §A4). Build `FreeText` as a **fresh slice**
  (`append(append([]string{}, traceKVProfile.FreeText...), "ServiceName")`); appending to the
  shared slice can write into its backing array and change the explorer profile.
- Blank `q`, or `q` that compiles to empty SQL → no query, no highlighting (`AND ()` is invalid
  SQL).
- SQL: `SELECT DISTINCT SpanId FROM otel_traces WHERE TraceId = ? AND (<compiled>) LIMIT ?`
  (5001), args `[traceID, compiled args..., 5001]`. Test `strings.Count(sql, "?") == len(args)`.
  `DISTINCT` because duplicate exports repeat span ids.
- Matches whose span isn't in the fetched set (truncated traces) are counted and reported:
  "N matches (M beyond the first 5000 spans, not shown)".
- UI: a GET form in the header (keeps `trace_id`, `tab`). Matching spans keep full opacity, the
  rest drop to 0.25 (combined with the Errors checkbox as AND). "k of N" with ◀ ▶ buttons that
  step through matches in start order and zoom to each. A compile error shows under the input;
  the page still renders.

## 10. Golden-corpus plan (PR 4, batched with spec 03 §9)

- `traces.html` trace-detail header: a "Flame graph" button → `/traces/view?trace_id=`.
- The waterfall's raw-span fetch (`traces.html:1015`) adds `&detail=1` and renders the PR 2
  blocks. Move the renderer into a new `static/sobs-span-detail.js` used by both templates
  (`trace_view.html` can load it from PR 2 on). Checked: `url_for('static', …)` is the plain
  `/static/<path:filename>` with no content hash (`urlmap_gen.go:186`, `base.html:738-742`), and
  the 6 captured `/static/…` cases are `sobs-ansi.js` and `rum.*` only, so a new static file
  changes no capture. Only the `<script src>` line in `traces.html` does, inside this PR's set.
- `aiActionPageTemplates` entry for `trace_view.html`.
- Optional, decide in review: point the `/traces` trace-id links at `/traces/view` (the flame graph
  is the required default view).
- **Expected changed captures: all 11 `/traces` cases**, because the raw-span JS lives in the
  `{% block scripts %}` (`traces.html:813-1315`), outside `{% if trace_detail %}`:
  `get__traces`, `get__traces__tracedetail`, `get__traces__tracedetailerr`,
  `get__traces__tracedetail_q_invalid`, `get__traces__tracedetail_paged`,
  `get__traces__tracedetail_offset_clamp`, `get__traces__tracesrich`,
  `get__traces__tracemetrics`, `get__traces__tracewindows`, `get__traces__tracedetail_service`,
  `get__traces__tracedetail_q`, plus `get__api_ai_helper_actions_manifest`. The 4 raw-span API
  cases must **not** change. Any other changed case means an unintended edit.
- Links from uncaptured pages (spec 03 endpoint page, spec 05 trace list, spec 07 edge page) to
  `/traces/view` need no re-capture and can ship in PR 1 when those pages exist.

## 11. Go code layout

| File | Content |
|---|---|
| `go/cmd/sobs/handlers_trace_view.go` (new) | `handleViewTraceView`; `traceViewSpansSQL()` returning `(sql, params)`; `traceViewModel` (dedupe, `buildSpanTree` call, `selfTimes`, `flameRows`, `serviceBreakdown`, `spanListRows`, `traceMap`, payload); PR 3 `traceSearchSQL` |
| `go/cmd/sobs/peer_rules.go` (new, or from spec 07) | `peerRules`, `peerKeySQL`, `peerKeyGo` |
| `go/cmd/sobs/sql_format.go` (new, PR 2) | `formatSQL` |
| `go/cmd/sobs/handlers_pathparam.go` | PR 2: `if r.URL.Query().Get("detail") == "1"` branch calling a new `s.rawSpanDetail(...)` |
| `go/cmd/sobs/urlmap_native.go` | `view_trace_view` |
| `go/cmd/sobs/server.go` | `s.route("/traces/view", s.handleViewTraceView)` |
| `templates/trace_view.html` (new) | `extends "base.html"`; same Jinja subset and ECharts pattern as spec 03 §6 |

## 12. Tests

1. **Pure Go:** `selfTimes` (§4 table), `flameRows` (§5.1 table), dedupe, a parent cycle
   (A→B→A: both reported in the cycle note, counted nowhere else), `serviceBreakdown`
   sums to 100 ± 0.01, `traceMap` (service edges, `(unknown)` caller, inferred attribution,
   `peer:` → `svc:` merge, entry-span error flag, red exit edge, inferred nodes suppressed when
   truncated), payload numbers ≤ 2^53, `formatSQL` vectors plus the whitespace invariant as
   `testing.F` seeds (they run under plain `go test`), error-summary precedence.
2. **FakeDB handler tests** rendering the real template: a populated trace; empty `trace_id`;
   not found; chDB error → 200 with `error_msg`; POST → 405; the count query is issued only when
   Q1 returns 5001 rows; `trace_id` never appears in SQL text. PR 2: without `detail` the SQL
   list and payload are unchanged; with `detail=1` (masking **on**) events, their `ts` strings
   and the `_truncated` flags come back intact rather than as the mask string, an event
   attribute named like a sensitive key (`password`) is masked, a mask pattern inside a stack
   trace is masked, and `sql` is derived from the masked value. PR 3: `?` count, compile error
   message, matches beyond the cap.
3. **chdb test** (`//go:build chdb`, `go/cmd/sobs/trace_view_chdb_test.go`) plus a
   **`Dockerfile.ci` line** (CI runs chdb tests only for `./goldenreplay/...` otherwise). Insert a
   trace through `ingestOTLPTraces` (after spec 02 PR A, with `kind`, an `exception` event and a
   link; before it, insert rows directly). Assert: `start_ns` is exact to the ns; Q1 order; the
   §8 detail query returns the `exception.stacktrace` event attribute and the link span id;
   PR 3's compiled filter returns the expected span ids.
4. `go test -tags chdb ./goldenreplay/...` is green **without** a re-capture for PRs 1–3.

Coverage floor 85.0 %: tests 1 + 2 must cover the new files without the chdb test.

## 13. Performance

Q1 scans `otel_traces` by `TraceId` with no skip index, like the waterfall (`ORDER BY
(ServiceName, SpanName, toDateTime(Timestamp))`). The page runs 2 queries (+1 when truncated)
against about 9 for the waterfall. Payload ≈ 5000 × ~250 B ≈ 1.3 MB at the cap. No join, so the
768 MB chDB cap (spec 07 §4.1) isn't a concern. Deferred: an optional `ts` hint (e.g. from the
explorer) to prune partitions.

## 14. Acceptance criteria

- `/traces/view?trace_id=X` shows the header, service breakdown bar, flame graph (zoom, pan,
  slider, colour by service/host/pod, Errors checkbox, click → side panel), span list with exec
  time, and the Map tab, for any stored trace, before T18.
- Exec time follows §4, and the §4/§5.1 vectors pass.
- PR 2: an error span shows type, message and stack trace (from events after T18, from span
  attributes before), and a DB span shows formatted SQL; all masked.
- PR 3: `service:x @http.status_code:>=500` and free text highlight the right spans; steps work.
- PRs 1–3 change no captured bytes; `git diff --stat main -- templates/` lists only new files.
  PR 4 changes exactly the §10 cases.
- Unit, FakeDB and chdb tests pass, the chdb test runs in CI, coverage ≥ 85.0 %.

## 15. Deferred

| Item | Where / when |
|---|---|
| Click a tag → add to in-trace query | needs a JS port of spec 05 quoting, or a server endpoint |
| Node duplication to break cycles in the map | if A→B→A traces are common and confusing |
| Focus on subtree (beyond zoom to span), flame-graph log markers | if asked |
| Concurrency-split exec time | if users find the sum-of-self-times denominator confusing |
| Partition-pruning `ts` hint | if the `TraceId` scan is slow on big stores |
| Traces over 5000 spans beyond the first 5000 | Very large traces are `[optional]`; revisit with paging |
| `/traces/view` as the default trace link | PR 4 review decision |
