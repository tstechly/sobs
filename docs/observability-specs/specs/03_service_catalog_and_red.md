# Spec 03 — Service catalog, service page, endpoint table (RED)

Covers gap rows **T1** (service list with RED), **T2** (service page: requests/errors/latency
timeseries, Apdex), **T3** (endpoint table + endpoint page with latency histogram), plus the cheap
part of **T13** (version breakdown table). Priority **P0**. Effort M.

Requirements: `01_REQUIREMENTS.md` §A1 (service page). SOBS today: no `/services`
route (route list `go/cmd/sobs/server.go:125-305`); the Summary page lists service names only
(`handleSummary`, `handlers_pages.go:3282-3293`); per-service `latency_p95_ms` and
`trace_error_ratio` exist only as derived signals on `/metrics` (`schema.sql:398-418`).

## 0. Shape of the change

Two PRs:

| PR | Content | Golden re-capture |
|---|---|---|
| **PR 1** | New route `/traces/services` (catalog, service page, endpoint page), one new Go file + one new template + a 3-line `url_for` registration file + tests | **None.** No existing template, route or SQL changes; `git diff --stat` must show no change under `templates/` other than the new files |
| **PR 2** (later, batched) | Nav entry + cross-links from captured pages (`/traces` service cells, trace-detail header, Summary service list) | Yes, one re-capture. Batch it with other nav/link changes (specs 04, 05) so the corpus is recaptured once |

PR 1 is zero-DDL. It reads only `otel_traces`. No new tables, views or MVs (`ensureSchema` never
upgrades existing stores, gap X5).

**Ordering.** PR 1 works before and after spec 02 PR A (T18, span kind from the OTLP `kind`
field). Before T18, `SpanKind` is `INTERNAL` for almost every OTLP span
(`ingestOTLPTraces`, `otlp_ingest.go:349`), so only **root** spans count as requests and services
that are only ever called by other services show `—` (see §3.1). The page states this, and the
same SQL becomes correct when T18 lands. No code change is needed at that point.

## 1. Requirements §A1 `[must]` coverage

| Requirement `[must]` (A1) | This spec | Why / where instead |
|---|---|---|
| Service catalog → per-service page | ✅ §2.1, §2.2 | |
| Requests & errors timeseries (hits, errors, % error rate) | ✅ §2.2 | |
| Latency percentile timeseries (p50/p95/p99) | ✅ §2.2 | Requirement A1 also lists avg, p75, p90, max columns: add `avg` and `max` (free), skip p75/p90 |
| Apdex over time | ✅ §2.2, formula is a SOBS choice (§3.4) | The requirements give no Apdex formula |
| Resources table, sortable by requests, percentiles, error rate, total time | ✅ §2.2 | "Configurable columns" deferred: fixed column set |
| Resource side panel: per-endpoint graphs + span summary | ✅ as an endpoint page (§2.3), not a side panel | Span summary = slowest + recent-error traces with links to the existing trace view |
| Monitors panel + suggested monitors | ❌ deferred | Needs spec 01 phase B (`apm` condition type). Add a "Create monitor" link in that PR |
| Export any graph to a dashboard | ❌ deferred | Needs chart-builder `otel_traces` source fixed (spec 00, X3) and an RED template |
| `[optional]` latency by version | ✅ partial: versions table (§2.2), no timeseries per version | Full deployment tracking = spec 10 |
| `[optional]` downstream "% time per dependency" | ❌ | Spec 07 (service map) |

## 2. Routes and UX

One route, three modes, picked by query params (same pattern as `/traces?trace_id=` switching to
trace detail, `handleViewTraces`, `handlers_pages.go:2873`):

| URL | Mode | Template |
|---|---|---|
| `/traces/services` | catalog | `templates/services.html` |
| `/traces/services?service=<name>` | service page | `templates/service.html` |
| `/traces/services?service=<name>&resource=<SpanName>` | endpoint page | `templates/service.html` (endpoint block) |

Common params: `from_ts`, `to_ts` (parsed with `parseTimeWindowArgs`, `query_filters.go:139`),
`range` (`15m|1h|4h|24h|7d`, default `1h`, ignored when `from_ts` is set), `sort`, `apdex_t_ms`.

Why `/traces/services` and not `/services`: base.html's client-side nav sync
(`syncActiveNavLinks`, `templates/base.html:1180-1196`) marks a nav link active when the current
path equals the link path **or starts with it plus `/`**. Under `/traces/…` the Traces nav item
stays active after hx-boost navigation without touching `base.html`. Server-side, the handler
passes endpoint `"view_traces"` to `renderPage` so the first render highlights Traces too
(base.html:922 compares `request.endpoint == 'view_traces'`; `baseContext` uses the endpoint
string for nothing else, `render.go:182-199`). Precedent for a sub-path: `/traces/help`.

### 2.1 Catalog (`/traces/services`)

Table, one row per `ServiceName` seen in `otel_traces` in the window:

| Column | Source |
|---|---|
| Service (link to service page) | `ServiceName` |
| Requests, Req/s | entry spans `count`, divided by window seconds |
| Error % | entry spans with `StatusCode = 'STATUS_CODE_ERROR'` / requests |
| p50 / p95 / p99 ms | quantiles of entry-span `Duration` |
| Spans (all) | all spans of the service in the window |
| Latest version | `argMax(ResourceAttributes['service.version'], Timestamp)`, blank if never set |

Rows with 0 requests show `—` in the RED columns and a muted hint "no entry spans: set SDK span
kind (needs T18) or check instrumentation". Sort param `sort ∈ {requests, error_rate, p95, p99,
spans, service}`, default `requests` desc (service asc). Limit 500 rows. Above the table: window
picker (`range` links + from/to inputs like `traces.html:69`), and a one-line definition of
"request" (entry span, §3.1).

### 2.2 Service page (`?service=`)

1. **Header**: service name, window, links: "Traces" → `url_for('view_traces', service=…,
   from_ts=…, to_ts=…)`, "Logs" → `url_for('view_logs', service=…, from_ts=…, to_ts=…)`,
   "Errors" → `url_for('view_errors', service=…, from_ts=…, to_ts=…)` (params verified:
   `handleViewTraces` `:2830,2838`, `handleViewLogs` `queryGetList(r,"service")`,
   `handleViewErrors` `queryGetList(r,"service")` + `parseTimeWindowArgs`).
2. **Summary tiles**: requests, req/s, error %, p50/p95/p99, Apdex for the whole window.
3. **Three ECharts timeseries** sharing one x axis (bucket = step, §3.5):
   - Requests per second, stacked: ok vs error (`(requests-errors)/step`, `errors/step`).
   - Error % (`errors/requests`, gap where requests = 0).
   - Latency ms: p50, p95, p99 lines (+ max as a faint line).
   - Apdex (0–1) as a fourth small chart or a second y axis on the error chart. Implementer's
     choice; keep it one chart, not a new chart framework.
4. **Endpoints table** (T3): one row per `SpanName` of the service's entry spans. Columns:
   endpoint (link to endpoint page), requests, req/s, error %, p50/p95/p99 ms, total time
   (`sum(Duration)`), % of service time (`total / Σ total`). Sort param `esort ∈ {requests,
   error_rate, p50, p95, p99, total_time}`, default `total_time` desc. Limit 200.
5. **Versions table** (T13 part): group by `ResourceAttributes['service.version']`, columns
   version, requests, error %, p95, first seen, last seen. Hidden when every row has an empty
   version.

### 2.3 Endpoint page (`?service=&resource=`)

Same header (plus "← all endpoints" link), tiles and timeseries as §2.2 filtered by
`SpanName = resource`, then:

- **Latency histogram**: bars of span count per power-of-two duration bucket (§4.5), x labels
  `≤1ms`, `≤2ms`, … formatted in Go (µs/ms/s).
- **Slowest 10** entry spans: time, duration, status, trace id → `url_for('view_traces',
  trace_id=…)` (opens the existing waterfall, `buildTraceDetail`).
- **Latest 10 errors**: same columns, `StatusCode = 'STATUS_CODE_ERROR'`, newest first, plus
  `StatusMessage`.

## 3. Definitions

### 3.1 Entry span (request)

Reuse `entrySpanPredicate` from spec 01 phase B. If it doesn't exist yet, define it in a new
`go/cmd/sobs/apm_sql.go`. Spec 01 then reuses it. **Amended definition** (spec 01 updated to
match):

```go
// entrySpanPredicate selects spans that represent a request entering a service.
// ponytail: before T18 (spec 02 PR A) SpanKind is almost always INTERNAL, so root spans carry
// the weight. Root CLIENT spans are excluded: /v1/ai and the AI helper write parentless CLIENT
// spans (handlers_v1_ingest.go:209-211, ai_llm.go) that are outbound calls, not requests.
const entrySpanPredicate = "(SpanKind IN ('SERVER','CONSUMER') OR (ParentSpanId = '' AND SpanKind != 'CLIENT'))"
```

The catalog query must **not** put the predicate in `WHERE`: that would hide downstream-only
services before T18. Group all spans by service and apply it through `countIf` /
`quantilesIf` (§4.1). Service and endpoint queries filter by `ServiceName = ?` first (it leads
the `otel_traces` sort key, `schema.sql:52`), so putting the predicate in `WHERE` there is fine.

SOBS-internal AI-helper spans (`aiHelperServiceName`, `ai_emit.go:91-95`) will appear as a
catalog row with spans but few or no requests. That's honest; don't special-case it.

### 3.2 Error

`StatusCode = 'STATUS_CODE_ERROR'` (written by `traceStatusCode`, `otlp_ingest.go:219-228`, and
the derived signal `trace_error_ratio`). No HTTP-status heuristics: OTel HTTP server
instrumentation already sets status Error on 5xx.

### 3.3 Latency

`Duration` is UInt64 nanoseconds (`schema.sql:37`). Use ClickHouse `quantilesIf(0.5, 0.95,
0.99)` (reservoir-sampled, same family as `latency_p95_ms`); convert to ms in Go. Quantiles of an
empty set come back as `nan`/`null` in JSON. Render `—`, never `0`.

**Not comparable with `/metrics`.** `latency_p95_ms` and `trace_error_ratio`
(`schema.sql:398-418`) aggregate **all** spans of a service; this page uses entry spans only.
The numbers will differ. State that in the page's definition line. Leave the derived signals
alone (captured, and alert rules depend on them).

### 3.4 Apdex (SOBS choice)

`01_REQUIREMENTS.md` lists "Apdex score over time" without a formula, so
this is the standard Apdex definition, chosen by SOBS:

```
satisfied  = non-error requests with Duration ≤ T
tolerating = non-error requests with T < Duration ≤ 4T
apdex      = (satisfied + tolerating / 2) / requests      -- errors count as frustrated
```

`T` = `apdex_t_ms` query param, default 500, clamped 1–60000. Not persisted per service
(persisting needs DDL, gap X5). The tile shows "T = 500 ms" with an input to change it.

### 3.5 Window, step and rates

All in Go, in pure functions (unit-test them). They are not service-specific: put them in a new
shared `go/cmd/sobs/page_window.go`, which specs 04, 05, 06, 07 and 10 reuse under these exact
names (create-or-reuse, `04_IMPLEMENTATION_ROADMAP.md` §3):

```go
// pageWindow returns the exact [from, to) window and the timeseries bucket step.
// Only the timeseries query floors its bounds to the step (seriesBounds); every other query
// uses the exact window, so fresh spans are never hidden.
func pageWindow(now time.Time, fromTS, toTS, rangeParam string) (from, to time.Time, stepS int, errMsg string)

// seriesBounds floors from/to to the step so every bucket is full and the same bounds feed the
// SQL filter and the per-bucket rate (otherwise the last, partial bucket always "dips").
func seriesBounds(from, to time.Time, stepS int) (sFrom, sTo time.Time)

// bucketAxis lists the bucket starts (unix s) sFrom … sTo−step. Fill policy is per page:
// fillBuckets (handlers_services.go) zero-fills counts; spec 04 leaves gaps as null.
func bucketAxis(sFrom, sTo time.Time, stepS int) []int64
```

- Default: `to = now`, `from = to − range` (`range` default 1h). Explicit `from_ts`/`to_ts` win.
- Reject windows longer than 7 days with an error message, as `parseTimeWindowArgs` does for bad
  input. ponytail: fixed cap; make it a setting only if someone asks.
- `stepS` = smallest of `60, 300, 900, 3600, 10800, 21600, 43200, 86400` giving ≤ 180 buckets.
- **Exact window** for the catalog, tiles, endpoints, versions, histogram, slowest and errors
  queries. `req/s = requests / (to − from).Seconds()`.
- **Floored window** for the timeseries only: `sFrom = floor(from/step)·step`,
  `sTo = floor(to/step)·step`; if that is empty, `sTo = sFrom + step`. Per-bucket
  `req/s = n / stepS`. The current, partial bucket is left out of the chart (at most one step:
  one minute for 1h, one hour for 7d). The tiles and tables above still include it.
- SQL bounds: format with the existing `normalizeChTimestampTime` (`query_filters.go:132`, UTC
  microseconds, the same format `from_ts`/`to_ts` use on `/traces`, `/logs`, `/errors`) and
  filter with `timeWindowConditions("Timestamp", …)` (`query_filters.go:182`).
- Zero-fill in Go: walk buckets `sFrom … sTo−step` and look up SQL rows by unix second. No
  `WITH FILL` (DateTime64 vs DateTime type traps, and Go fill is unit-testable with FakeDB).

## 4. SQL

Rules for every query:
- Parameterized (`?`) only. `service`, `resource`, `T` and bounds are user input.
- **No alias may equal an `otel_traces` column name** (`Timestamp`, `Duration`, `SpanName`,
  `ServiceName`, `StatusCode`, …). ClickHouse lets an alias shadow the column in `WHERE`, which
  silently changes results. Aliases below are lower-case for that reason.
- `<W>` = `Timestamp >= parseDateTime64BestEffort(?, 9) AND Timestamp < parseDateTime64BestEffort(?, 9)`.
- `<E>` = `entrySpanPredicate`.
- `<ERR>` = `StatusCode = 'STATUS_CODE_ERROR'`.
- Every query below must run in the chdb execution test (§7). The sketches are not
  pre-verified against chDB.

### 4.1 Catalog

```sql
SELECT ServiceName                                   AS service,
       countIf(<E>)                                  AS requests,
       countIf(<E> AND <ERR>)                        AS errors,
       quantilesIf(0.5, 0.95, 0.99)(Duration, <E>)   AS lat_ns,
       count()                                       AS spans,
       argMax(ResourceAttributes['service.version'], Timestamp) AS latest_version
  FROM otel_traces
 WHERE <W> AND ServiceName != ''
 GROUP BY ServiceName
 ORDER BY <sort expr> 
 LIMIT 500
```

`<sort expr>` comes from a Go allowlist map (`requests DESC`, `errors / greatest(requests, 1) DESC`,
`lat_ns[2] DESC`, `lat_ns[3] DESC`, `spans DESC`, `service ASC`), never from the raw param.

### 4.2 Service / endpoint tiles

```sql
SELECT count()                                       AS requests,
       countIf(<ERR>)                                AS errors,
       quantiles(0.5, 0.95, 0.99)(Duration)          AS lat_ns,
       max(Duration)                                 AS max_ns,
       avg(Duration)                                 AS avg_ns,
       countIf(NOT <ERR> AND Duration <= ?)          AS apdex_sat,     -- T ns
       countIf(NOT <ERR> AND Duration > ? AND Duration <= ?) AS apdex_tol  -- T ns, 4T ns
  FROM otel_traces
 WHERE ServiceName = ? AND <E> AND <W> [AND SpanName = ?]
```

### 4.3 Timeseries

Same columns as 4.2, plus the bucket. **The only query whose `<W>` uses the floored
`seriesBounds`** (§3.5):

```sql
SELECT toUnixTimestamp(toStartOfInterval(Timestamp, INTERVAL ? SECOND)) AS bucket_s, ...4.2 columns...
  FROM otel_traces
 WHERE ServiceName = ? AND <E> AND <W floored> [AND SpanName = ?]
 GROUP BY bucket_s
 ORDER BY bucket_s
```

Tiles (4.2) can be computed by summing buckets in Go except the quantiles, so keep 4.2 as its own
query: quantiles don't merge.

### 4.4 Endpoints and versions

```sql
SELECT SpanName                                      AS resource,
       count()                                       AS requests,
       countIf(<ERR>)                                AS errors,
       quantiles(0.5, 0.95, 0.99)(Duration)          AS lat_ns,
       sum(Duration)                                 AS total_ns
  FROM otel_traces
 WHERE ServiceName = ? AND <E> AND <W>
 GROUP BY SpanName
 ORDER BY <esort expr>
 LIMIT 200
```

% of service time = `total_ns / Σ total_ns` over the returned rows, computed in Go. With more than
200 endpoints it is "% of the top 200", so label the column that way when 200 rows come back.

(Spec 10 PR 3 replaces the versions query below with a 30-day lookback query, spec 10 §5.1.)
Versions: same `WHERE`, `GROUP BY ResourceAttributes['service.version'] AS version`, columns
`requests`, `errors`, `quantile(0.95)(Duration) AS p95_ns`, `min(Timestamp) AS first_seen`,
`max(Timestamp) AS last_seen`, `ORDER BY last_seen DESC LIMIT 20`.

`ResourceAttributes` is already stored for OTLP spans (`otlpStringifyAttrs(resAttrs)`,
`otlp_ingest.go:350`), so the versions table works today, independent of spec 02.

### 4.5 Endpoint page extras

```sql
-- histogram: power-of-two microsecond buckets
SELECT toUInt64(exp2(ceil(log2(greatest(Duration, 1000) / 1000)))) AS le_us, count() AS n
  FROM otel_traces
 WHERE ServiceName = ? AND SpanName = ? AND <E> AND <W>
 GROUP BY le_us ORDER BY le_us

-- slowest / latest errors (two queries, LIMIT 10 each)
SELECT Timestamp AS ts, TraceId AS trace_id, SpanId AS span_id, Duration AS dur_ns,
       StatusCode AS status, StatusMessage AS status_message
  FROM otel_traces
 WHERE ServiceName = ? AND SpanName = ? AND <E> AND <W> [AND <ERR>]
 ORDER BY dur_ns DESC | ts DESC
 LIMIT 10
```

Queries per request: catalog 1; service page 4 (tiles, timeseries, endpoints, versions); endpoint
page 5 (tiles, timeseries, histogram, slowest, errors). All filter on `ServiceName` first except
the catalog.

## 5. Go code

| File | Content |
|---|---|
| `go/cmd/sobs/handlers_services.go` (new) | `handleViewServices` (mode switch), the SQL builders (one func per query returning `(sql string, params []any)` so FakeDB tests can assert text and params), `fillBuckets` (zero-fill over `bucketAxis`), `apdex`, `formatDurationNs`, sort allowlists |
| `go/cmd/sobs/page_window.go` (new, shared) | `pageWindow`, `seriesBounds`, `bucketAxis` (§3.5) |
| `go/cmd/sobs/apm_sql.go` (new, only if spec 01 phase B hasn't created `entrySpanPredicate`) | the predicate constant (§3.1) |
| `go/cmd/sobs/urlmap_native.go` (new) | `func init() { endpointPaths["view_services"] = "/traces/services" }` with a comment: `urlmap_gen.go`'s generator input (`migration/manifest/`) no longer exists, so post-cutover endpoints are registered here |
| `go/cmd/sobs/server.go` | one line next to `s.route("/traces", …)` (`server.go:282`): `s.route("/traces/services", s.handleViewServices)` |

- **Method guard.** `/traces/services` isn't in `rawRouteAllow` (`route_allow_gen.go`), so
  `route()` registers it unguarded (`route_guard.go:62-75`). The handler must answer anything
  other than GET/HEAD with 405 and `Allow: GET, HEAD`.
- **AI action map.** Don't add the new templates to `aiActionPageTemplates`
  (`ai_helper_context.go:133`). `actionMetaForID` (`ai_action_execute.go:87`) scans it in sorted
  page order and `/api/ai/helper/actions/manifest` is captured; add them in PR 2.
- **Render.** `s.renderPageReq(w, r, "services.html"|"service.html", "view_traces", ctx)`
  (`handlers_pages.go:502`, populates `request.args` for the picker). Pass `"view_traces"`
  deliberately (§2) with a comment.
- **Unknown service** (`service=` given, zero spans in the window): render the service page
  with an empty state ("no spans for <service> in this window") and HTTP 200, not 404. The window
  may simply be wrong.
- **Errors.** A query error renders the page with `error_msg` (same pattern as
  `handleViewTraces`, `error_msg` in the ctx). Never 500 on a chDB error.
- **Number formatting** in Go, not the template: ms with 2 decimals, `%` with 1 decimal,
  req/s with 3 significant digits, `—` for undefined.

## 6. Templates

- `templates/services.html`, `templates/service.html`. Both `{% extends "base.html" %}` and reuse
  `_page_header_macros.html` (`render_page_header`) like `traces.html:1-6`.
- **Template engine.** `go/internal/render` is a Jinja-subset engine. Use only constructs that
  already appear in `traces.html` or `metrics_anomaly.html` (`extends`, `block`, `from … import`,
  `for`, `if`, `url_for`, `| tojson`, `super()`). Don't introduce new filters or tests.
- **Charts.** Load `echarts.min.js` and pass rows with `{{ rows | tojson }}`, like
  `metrics_anomaly.html:356-385` (including its dark-theme detection). No new JS files and no new
  dependencies.
- Templates are read from disk (`SOBS_TEMPLATE_DIR`, default `templates`, `main.go:97`), and
  every Dockerfile copies `templates/` whole (`Dockerfile.go:57`, `Dockerfile.ci:49`), so new
  files ship with no packaging change.
- Follow the responsive rules already in the repo (`mobile_breakpoint_max`, tables wrapped in
  `.table-responsive`).

## 7. Tests

The golden replay will **not** cover the new route, and FakeDB only checks SQL text, so the PR
needs all three:

1. **Pure-Go unit tests** (`page_window_test.go`, `handlers_services_test.go`): `pageWindow`
   (default 1h, explicit from/to unchanged, 7-day cap, step choice at 1h/24h/7d), `seriesBounds`
   (flooring, empty-after-floor), `bucketAxis`, a check that only the timeseries builder gets floored bounds, `fillBuckets`
   (gaps become zero rows, order), `apdex` (all satisfied = 1, all errors = 0, mixed), the
   sort allowlist (unknown `sort` falls back to the default, never reaches SQL), duration
   formatting.
2. **Handler tests with `storetest.FakeDB`** that render the real templates through
   `go/internal/render` with **non-empty** rows for all three modes, plus: empty catalog, unknown
   service, NaN/null quantiles (render `—`), query error → `error_msg`, POST → 405. Assert the
   SQL params, including that `service`/`resource` never appear in the SQL text.
3. **chdb execution test** (`//go:build chdb`, e.g. `go/cmd/sobs/services_chdb_test.go`):
   insert a small fixture of spans (two services; `svc-a` with a root INTERNAL span, a SERVER
   span with a non-empty parent, a CLIENT root span that must not count, and a SERVER span with
   a non-empty parent and `StatusCode = 'STATUS_CODE_ERROR'`; `svc-b` with only non-root
   INTERNAL spans) into a temp chDB, run every query from §4, and assert:
   `svc-a` requests = 3 (root INTERNAL + SERVER + error SERVER), errors = 1, CLIENT root excluded;
   with a fixed `now` that is not on a step boundary, a span stamped just before `now` appears in
   the catalog (exact window) but not in the timeseries (floored);
   `svc-b` present with requests = 0 and spans > 0; quantiles of the empty set handled;
   histogram bucket bounds; no alias shadowing (a known `Duration` filter returns the expected
   row count). **Add a `Dockerfile.ci` line** running it with `-tags chdb`. CI otherwise runs
   chdb-tagged tests only for `./goldenreplay/...` (`Dockerfile.ci:85-86`).

Coverage floor 85.0 % (`go/COVERAGE_FLOOR`) applies to the combined run; tests 1 and 2 must cover
the new file without relying on the chdb test.

## 8. Performance

- Single embedded chDB, ~1 GB RAM target, DB access serialized (02 §0). The catalog scans every
  span in the window. ClickHouse quantile states are bounded (reservoir), so memory is
  O(services). Time is O(spans in window). Partition pruning by `toDate(Timestamp)`
  (`schema.sql:51`) keeps a 1h window cheap; 7 days is the worst case and the reason for the cap.
- Service and endpoint queries use the `ServiceName` prefix of the sort key.
- No caching in PR 1. ponytail: add a 30 s per-URL cache only if a slow page shows up in the
  request log.

## 9. Golden-corpus plan (PR 2, later)

Changes that need a re-capture, to batch with specs 04/05 nav work:
- `templates/base.html`: no new nav item needed (Services lives under Traces); optionally a
  "Services" tab strip on `traces.html` (`Spans | Services`).
- Link `ServiceName` cells in `/traces` and the trace-detail header to the service page.
- Link the Summary page's service names (`handleSummary`) to the service page.
- Spec 05 PR 4: an "Open in explorer" link in the `/traces` filter form (passing `service`,
  `from_ts`, `to_ts`, not the regex `q`), a `traces_help.html` paragraph with `key:value`
  examples, and `aiActionPageTemplates` entries for the new pages (this changes the captured
  `/api/ai/helper/actions/manifest`). Spec 04's links from `/metrics` and `/metrics/anomaly`
  belong here too.
- Spec 06 PR 5: an "Open in explorer" link in the `/logs` filter form (structured filters only,
  translated to `service:`/`status:`/`trace_id:` terms, spec 06 §10), a `logs_help.html`
  paragraph, and an `aiActionPageTemplates` entry for `/logs/explore`. Optionally the gap L15 fix
  (`has_tag()` → `lower(hex(MD5(…)))`), which changes `get__logs__logsview_sql_hastag`.
- Spec 07 PR 3: a "Map" link on `/traces` to `/traces/map` and an `aiActionPageTemplates` entry
  for `service_map.html`.
- Spec 08 PR 4: a "Flame graph" button in the trace-detail header to `/traces/view`, the
  waterfall's raw-span panel fetching `detail=1` through the new `static/sobs-span-detail.js`
  (error, stack, SQL blocks), and an `aiActionPageTemplates` entry for `trace_view.html`. The
  raw-span JS is in `{% block scripts %}`, outside `{% if trace_detail %}`, so all 11
  `get__traces*` cases change; the 4 `/api/traces/span/…` cases must not.
- Spec 09 PR 6: a "Log pipelines" card or link on `/settings` (`settings.html`) to
  `/settings/logs`, and an `aiActionPageTemplates` entry for `settings_logs.html`. This changes
  the captured `get__settings` case (not the `get__settings_help*` ones).
- Spec 10 PR 5: `env`/`version` scope on `/traces`, `/logs` (structured and `sql` branches)
  and `/errors`. The handler condition, the `_svctag_scope.html` selector, hidden form inputs and
  scope-keeping pagination/sort links ship together, and the condition is added only when a
  scope is set. The service page's "(all envs)" hints next to those links go away. This adds
  every `get__errors*` case to the changed set.
- Spec 01 `query` field (needs spec 05 PR 1 and spec 06 PR 1): a `query` input on the `log`
  condition row of `/settings/notifications`, compiled with `compileKV(query, logKVProfile)` at
  save (flash on error) and on each tick (spec 01 "Non-goals" and B.2). Spec 01 C's state badges
  too, if C missed spec 01 B's re-capture. Both change `get__settings_notifications`.
- Ordering and scope: [04_IMPLEMENTATION_ROADMAP.md](../04_IMPLEMENTATION_ROADMAP.md) §4 (R3).
  An item whose target PR hasn't merged is dropped from this batch, not waited for.
- Expected changed captures: every `get__traces*` case and `get__` (summary), plus
  `get__api_ai_helper_actions_manifest` when the AI action entries are added, the
  `get__metrics*` cases that get spec 04's links, and every `get__logs*` case (17 `/logs` +
  `get__logs_help`) for spec 06's link. Verify with the replay diff; any other changed
  route means an unintended edit.

## 10. Acceptance criteria

- `/traces/services` lists every service with spans in the window, RED columns per §2.1, and
  `—` for services with no entry spans.
- Service page shows tiles, 3–4 charts, endpoints table, versions table (when versions exist);
  links to traces/logs/errors carry service and window.
- Endpoint page shows histogram, slowest 10 and latest 10 errors with working trace links.
- Changing `range`, `from_ts`/`to_ts`, `sort`, `esort`, `apdex_t_ms` round-trips through the URL.
- Traces nav item is active on all three modes, both on full load and after hx-boost navigation.
- No existing template, route or golden case changed: `go test ./goldenreplay/...` (chdb) is
  green without a re-capture; `git diff --stat main -- templates/` lists only the two new files.
- Unit + FakeDB + chdb tests pass; the new chdb test runs in CI via `Dockerfile.ci`; coverage
  ≥ 85.0 %.

## 11. Deferred

| Item | Where |
|---|---|
| Monitors panel / "create monitor from this endpoint" | spec 01 phase B (`apm` type) |
| Export graph to dashboard | after spec 00 (X3) |
| Env filter (`deployment.environment[.name]`) | spec 10 PR 2 (T14): `env`/`version` params on all three modes |
| Per-version timeseries, new-errors-per-version | spec 10 PR 3 (T13). It **replaces §4.4's versions query** with a 30-day lookback query (window-clipped first/last seen would make every error type look new) and shows the table when the lookback has ≥ 2 tagged versions |
| Downstream time breakdown, dependency table | spec 07 (T4) |
| Per-service Apdex T persistence | needs DDL → gap X5 upgrade step |
| Sparklines in the catalog | add one bucketed catalog query if users ask |
| Pre-aggregated RED (MV) | only if §8 shows raw scans are too slow; needs X5 |
