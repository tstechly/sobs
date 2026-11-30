# Spec 04 — Metrics catalog and metrics explorer

Covers gap rows **M6** (metrics catalog, P1), **M5** (metrics explorer, P0) and the query side
of **M4** (histogram percentiles, P0). **M7** (functions) is sketched in §10 and deferred.
Effort M overall: three small PRs.

Requirements: `01_REQUIREMENTS.md` §C2 (scope by tag, space aggregation by tag, time
rollup), §C3 (Metrics Explorer, Metrics Catalog), §C1 (distribution percentiles). SOBS today:
`/metrics` lists derived signals; `/metrics/anomaly?metric=` (`handleViewMetricsAnomaly`,
`handlers_pages.go:2193`) reads `v_otel_metrics_anomaly`, i.e. the 1-minute **average per
`AttrFingerprint`**, with no way to pick a metric, scope by an arbitrary attribute, group, choose
an aggregation, see a counter rate, or see a histogram percentile. Metric names are listed only
by the MCP tool `mcpGetMetricNames` (`mcp_tools.go:281`) and the builder options endpoint
(`handlers_misc.go:249`).

## 0. Shape of the change

| PR | Content | Depends on | Golden re-capture |
|---|---|---|---|
| **PR 1** | `/metrics/catalog` (M6) | nothing | **None** |
| **PR 2** | `/metrics/explorer` for gauges and non-monotonic sums, group-by, export to dashboard (M5) | nothing; reuses spec 03's window helpers if landed | **None** |
| **PR 3** | Explorer: counter rate and histogram percentiles/avg/count (M5 + M4 query side) | **spec 02 PR B merged** (B1 resource attrs give per-instance identity; B5 `counterRateSQL`) | **None** |
| later | Links into the explorer/catalog from `/metrics`, `/metrics/anomaly`, the catalog → anomaly view | — | Yes. Batch it into spec 03 §9's single re-capture PR; don't open a new one |

All three PRs are **zero-DDL** (they only read existing tables; gap X5: `ensureSchema` never
upgrades an existing store). None edits an existing template, route, SQL string or Go map that a
captured response reads.

**Why PR 3 waits for spec 02 PR B.** Counter rates and histogram deltas need per-instance
series. Today metric `Attributes` holds data-point attributes only, so two pods exporting the
same data-point attributes are one "series" and their cumulative values interleave: every
bucket looks like a reset. Spec 02 §B1 merges resource attributes (`host.name`, `k8s.pod.name`,
…) into `Attributes`, which separates them. Gauges are averaged per bucket, so PR 2 is correct
(if coarse) without B1.

## 1. Requirements `[must]` coverage

| Requirement | This spec | Notes |
|---|---|---|
| C3 Explorer: pick any metric by name | ✅ PR 2 | picker lists metrics seen in the last 24 h (requirement C3: silent >24 h metrics are hidden), any name can be typed |
| C2 scope by tag | ✅ PR 2 | `service` + repeated `attr=key:value` equality. `!=`, wildcards, OR → after spec 05's query compiler |
| C2 space aggregation sum/min/max/avg **by tag** | ✅ PR 2 | one group-by key (`service` or an attribute key). Multi-key group-by deferred |
| C2 time rollup avg/sum/min/max/count with interval | ✅ PR 2 | interval is automatic (≤ 180 buckets); `rollup` picks the function |
| C1 COUNT/RATE semantics | ✅ PR 3 | monotonic sums show per-second rate by default |
| C1/[optional] distribution percentiles | ✅ PR 3 | p50/p75/p90/p95/p99 from merged buckets, avg, count rate |
| C3 export to dashboard | ✅ PR 2 (single series only, §5.4) | grouped and histogram export deferred (§10) |
| C3 export to monitor | ❌ | add a "create alert" link once spec 01 phase B's `metric` condition exists |
| C3 split graph per tag value | ❌ | one chart with one line per group instead |
| C3 Metrics Catalog: type, unit, tag keys, series count, filter | ✅ PR 1 (+ per-metric header in PR 2) | "interval" not shown |
| C4 functions (`a/b`, timeshift, top N) | partial: top 20 groups | rest §10 |

## 2. Shared rules (all PRs)

### 2.1 Routes, nav highlight, method guard

| URL | Handler | Template |
|---|---|---|
| `/metrics/catalog` | `handleViewMetricsCatalog` | `templates/metrics_catalog.html` |
| `/metrics/explorer` | `handleViewMetricsExplorer` | `templates/metrics_explorer.html` |

- Same zero-re-capture pattern as spec 03 §2: render with endpoint **`"view_metrics"`**, which
  `base.html:927` already lists in its server-side highlight (`request.endpoint in
  ('view_metrics', 'view_metrics_anomaly', 'view_metrics_rules')`), and the client-side
  `syncActiveNavLinks` prefix match (`/metrics` + `/`) covers boosted navigation. Comment the
  choice in code.
- Neither path is in `go/testdata/manifest.json` (checked: only `/metrics`, `/metrics/anomaly`,
  `/metrics/help*`, `/metrics/rules*`). Register with `s.route(...)` next to
  `s.route("/metrics/anomaly", …)` (`server.go:285`).
- Not in `rawRouteAllow`, so `route()` registers them unguarded: answer anything except
  GET/HEAD with 405 and `Allow: GET, HEAD`.
- `url_for` names `view_metrics_catalog`, `view_metrics_explorer`: add them in
  `urlmap_native.go`'s `init()` (created by spec 03; create it if spec 03 hasn't landed).
- **Do not** add the new pages to `aiActionPageTemplates` (`ai_helper_context.go:133`).
  `actionMetaForID` (`ai_action_execute.go:87`) scans that map in sorted page order, and
  `/api/ai/helper/actions/manifest` is captured. Adding pages is a later, re-captured change.

### 2.2 Window and step

Reuse spec 03 §3.5: `range` ∈ `15m|1h|4h|24h|7d` (default `1h`), `from_ts`/`to_ts` win,
**7-day maximum length**, step = smallest of `60, 300, 900, 3600, 10800, 21600, 43200, 86400`
giving ≤ 180 buckets, timeseries bounds floored to the step (`seriesBounds`).

- `pageWindow`, `seriesBounds` and `bucketAxis` live in `go/cmd/sobs/page_window.go`
  (spec 03 §3.5). Create-or-reuse: if spec 03 hasn't landed, create that file here with spec
  03's exact signatures and spec 03 reuses it.
- **Cap length, not age.** Don't reject windows older than the raw TTL.
  `ttl_only_drop_parts = 1` (`schema.sql:148`) keeps raw rows until a whole daily part expires,
  a raised `SOBS_RAW_METRICS_TTL_HOURS` keeps more, and the golden fixture's metric rows are
  from 2024 (`metrics_retention.go:21`). An empty result shows "Raw metric points
  are kept `SOBS_RAW_METRICS_TTL_HOURS` h (now N h); older history is only in the 1-minute
  averages on /metrics/anomaly".
- **No zero-fill.** Spec 03's `fillBuckets` zero-fills request counts. For gauges, rates and
  percentiles an empty bucket is a **gap** (`null` in the chart data, `connectNulls: false`).
  Walk `bucketAxis` (spec 03 §3.5) with a null-filling twin of `fillBuckets`. Unit-test it.
- Time filter column: `TimeUnixMs` (DateTime). The partition key is `toDate(TimeUnixMs)`
  (`schema.sql:146`), so filtering on `TimeUnix` alone wouldn't prune partitions. Use
  `timeWindowConditions("TimeUnixMs", …)` (`query_filters.go:182`) with
  `normalizeChTimestampTime` bounds, and bucket with `toStartOfInterval(TimeUnixMs, INTERVAL ?
  SECOND)`.

### 2.3 SQL rules

- Parameterized (`?`) for every user value: metric, service, attribute keys **and** values,
  group-by key, bounds, step. The only spliced tokens are function names from Go allowlists
  (`rollup`, `space`) and fixed table names from the kind dispatch (§3).
- **No alias may equal a column name** of the table read (`Value`, `Count`, `Sum`, `Attributes`,
  `ServiceName`, `MetricName`, `TimeUnix`, `TimeUnixMs`, …). Aliases are lower-case (`value`,
  `v`, `svc`, `sid`, `grp`, `bucket_s`); ClickHouse identifiers are case-sensitive, so `value`
  doesn't shadow `Value`.
- `UNION ALL` with a trailing `ORDER BY`/`LIMIT` sorts only the last branch in ClickHouse. Wrap
  unions: `SELECT * FROM (… UNION ALL …) ORDER BY … LIMIT …`.
- Iterate attribute filters in **sorted key order** so SQL text and args are deterministic.
- Per-instance series id: `(ServiceName, cityHash64(toString(Attributes)))` (spec 02 §B1/§B6).
- Every query must run in the chdb execution test (§8). The sketches below are **not**
  pre-verified against chDB.

### 2.4 Rendering

Templates `{% extends "base.html" %}`, reuse `_page_header_macros.html`, use only Jinja-subset
constructs already present in `traces.html`/`metrics_anomaly.html`, ECharts via
`echarts.min.js` and `{{ rows | tojson }}` with the dark-theme detection of
`metrics_anomaly.html:356-385`. Numbers are formatted in Go (`—` for undefined). Query errors
render the page with `error_msg` (`publicDashboardQueryError`), never a 500. No new JS files, no
new dependencies. Tables in `.table-responsive`.

## 3. Kind dispatch (what "value" means)

The same metric name can exist in several tables (and services). `kind` ∈ `gauge|sum|histogram`
is a URL param. When it's absent, the explorer runs the per-metric info query (§5.1) and picks
the kind with the most points in the window; when more than one kind exists it shows a chooser
("also reported as: sum (3 services)").

| Stored as | Condition | Default display | `rollup` (per series, per bucket) | `space` (across series, per group) | PR |
|---|---|---|---|---|---|
| `otel_metrics_gauge` | — | avg | `avg` (default), `min`, `max`, `sum`, `count` | `avg` (default), `sum`, `min`, `max` | 2 |
| `otel_metrics_sum` | `IsMonotonic = 0` (UpDownCounter) | treated as a gauge | same as gauge | `sum` (default), `avg`, `min`, `max` | 2 |
| `otel_metrics_sum` | `IsMonotonic = 1` (counter), `as=rate` (default) | per-second rate via `counterRateSQL` (cumulative: per-series lag/reset; delta: `Σ/step`) | n/a | `sum` (default), `avg`, `min`, `max` | 3 |
| `otel_metrics_sum` | `IsMonotonic = 1`, `as=value` | the raw cumulative value, as a gauge (debug view) | gauge rollups | gauge spaces | 3 |
| `otel_metrics_histogram` | `stat` ∈ `p50,p75,p90,p95` (default)`,p99` | percentile of the **merged** distribution per group and bucket (§6.3) | n/a | n/a: merging is the space aggregation (distribution semantics; never average percentiles) | 3 |
| `otel_metrics_histogram` | `stat` ∈ `avg`, `count_rate` | `ΣΔsum / ΣΔcount`; `ΣΔcount / step` | n/a | n/a | 3 |

A sum row set with mixed `IsMonotonic` values uses `max(IsMonotonic)` from §5.1. Until PR 3,
`kind=sum` with `IsMonotonic = 1` renders "counter rates arrive with spec 02 PR B; showing raw
cumulative values" and uses the gauge path (honest, and still useful to see resets).

## 4. PR 1 — `/metrics/catalog` (M6)

Table, one row per (metric, kind) in the window (default `1h`):

| Column | Source |
|---|---|
| Metric (link → explorer with `metric` and `kind`) | `MetricName` |
| Kind | `gauge`, `counter` (sum, monotonic), `updown` (sum, non-monotonic), `histogram` |
| Unit, Description | `any(MetricUnit)`, `any(MetricDescription)` |
| Series (data-point attrs) | `uniq(AttrFingerprint)`. Label it exactly so: pods with identical data-point attributes count once. The exact per-instance count is in the explorer header (§5.1) |
| Services | `uniq(ServiceName)` |
| Points | `count()` |
| Last seen | `max(TimeUnixMs)` |

Filters: `q` (name substring, `positionCaseInsensitive(MetricName, ?) > 0`), `service`, `kind`.
Sort: name asc (fixed). Limit 1000 rows, with a "showing 1000 of N" notice when hit (run
`count()` only if the limit is hit, or render "1000+").

**Keep the list query off the `Attributes` map.** DB access is serialized and the target is
~1 GB RAM; reading every map in the window for every metric is the most expensive thing this
page could do. Attribute keys and the exact series count live on the per-metric explorer
header, where the query is filtered to one metric.

```sql
SELECT * FROM (
  SELECT MetricName AS metric, 'gauge' AS kind, 0 AS monotonic,
         any(MetricUnit) AS unit, any(MetricDescription) AS description,
         uniq(AttrFingerprint) AS fp_series, uniq(ServiceName) AS services,
         count() AS points, max(TimeUnixMs) AS last_seen
    FROM otel_metrics_gauge
   WHERE <W> [AND ServiceName = ?] [AND positionCaseInsensitive(MetricName, ?) > 0]
   GROUP BY MetricName
  UNION ALL
  SELECT MetricName, 'sum', max(IsMonotonic), any(MetricUnit), any(MetricDescription),
         uniq(AttrFingerprint), uniq(ServiceName), count(), max(TimeUnixMs)
    FROM otel_metrics_sum WHERE <W> [...] GROUP BY MetricName
  UNION ALL
  SELECT MetricName, 'histogram', 0, any(MetricUnit), any(MetricDescription),
         uniq(AttrFingerprint), uniq(ServiceName), count(), max(TimeUnixMs)
    FROM otel_metrics_histogram WHERE <W> [...] GROUP BY MetricName
)
ORDER BY metric, kind
LIMIT 1001
```

`<W>` = `TimeUnixMs >= parseDateTime64BestEffort(?, 9) AND TimeUnixMs < parseDateTime64BestEffort(?, 9)`
(exact window, not floored). Filter args repeat once per branch; build them with one helper
so the order can't drift. The `kind` filter drops whole branches in Go instead of adding SQL.

Page extras: window picker (as spec 03), filter inputs, a muted line "Raw points are kept N h
(`SOBS_RAW_METRICS_TTL_HOURS`)". Each row also links "anomaly view" →
`url_for('view_metrics_anomaly', metric=…)`. That is a link **from** the new page, so no
re-capture.

## 5. PR 2 — `/metrics/explorer` (gauges, up/down sums, export)

### 5.1 Page states and the per-metric info query

- **No `metric`**: picker only. `<input list>` + `<datalist>` from
  `SELECT MetricName AS metric, MetricKind AS kind FROM otel_metrics_1m_agg
   WHERE MinuteBucket >= now() - INTERVAL 24 HOUR GROUP BY metric, kind ORDER BY metric LIMIT 2000`.
  The 1-minute rollup table is far smaller than the raw tables and has no TTL. Free text is
  allowed, so a metric silent for >24 h can still be typed.
- **`metric` set**: run the info query for that metric over the page window, one branch per
  table (wrapped union, §2.3):

```sql
SELECT 'gauge' AS kind, count() AS points, uniq(ServiceName) AS services,
       uniq(ServiceName, cityHash64(toString(Attributes))) AS series,
       any(MetricUnit) AS unit, any(MetricDescription) AS description, 0 AS monotonic,
       groupUniqArrayArray(200)(mapKeys(Attributes)) AS attr_keys
  FROM otel_metrics_gauge WHERE MetricName = ? AND <W>
-- UNION ALL the same for otel_metrics_sum (max(IsMonotonic)) and otel_metrics_histogram
```

  It fills the header (unit, description, kind chooser, exact per-instance series count) and the
  `<datalist>` of attribute keys for the group-by and filter inputs (plus the literal `service`).
  Attribute **value** suggestions are deferred.

### 5.2 URL params

| Param | Values | Default |
|---|---|---|
| `metric` | metric name | — |
| `kind` | `gauge`, `sum`, `histogram` | §3 auto |
| `service` | service name | all |
| `attr` (repeatable) | `key:value`, split on the **first** `:` | none |
| `group_by` | `service` or an attribute key | none (one series) |
| `rollup` | §3 allowlist | per kind |
| `space` | §3 allowlist | per kind |
| `as` (counters, PR 3) | `rate`, `value` | `rate` |
| `stat` (histograms, PR 3) | §3 | `p95` |
| `range`, `from_ts`, `to_ts` | §2.2 | `1h` |

Unknown `rollup`/`space`/`stat` fall back to the default (never reach SQL). An `attr` without
`:` is ignored with a notice.

### 5.3 Gauge / up-down query

Two-level aggregation (requirement C2): time rollup per series per bucket, then space
aggregation across series per group.

```sql
SELECT bucket_s, grp, <space>(v) AS value, count() AS n_series
  FROM (
    SELECT toUnixTimestamp(toStartOfInterval(TimeUnixMs, INTERVAL ? SECOND)) AS bucket_s,
           ServiceName                          AS svc,
           cityHash64(toString(Attributes))     AS sid,
           <grp expr>                           AS grp,      -- '' | ServiceName | Attributes[?]
           <rollup>(Value)                      AS v         -- count → toFloat64(count())
      FROM <otel_metrics_gauge | otel_metrics_sum>
     WHERE MetricName = ? AND <W floored> [AND IsMonotonic = 0 | per §3]
           [AND ServiceName = ?] [AND Attributes[?] = ? …]
     GROUP BY bucket_s, svc, sid, grp
  )
 GROUP BY bucket_s, grp
 ORDER BY bucket_s, grp
 LIMIT 200001
```

- Floored bounds (`seriesBounds`) like spec 03's timeseries, so the current partial bucket is
  left out and every plotted bucket is full.
- **Row guard.** Rows are tiny, so the cap is high (≈ 1 100 groups × 180 buckets). More than
  200 000 rows → **don't plot** (the `ORDER BY` would have cut the newest buckets, and top-20
  can't rank a truncated set); show "too many groups: add a filter, pick another group-by or a
  shorter window". ponytail: fixed guard, not a setting.
- **Top 20 groups.** In Go, rank groups by the mean of their non-null bucket values, descending,
  ties by `grp` ascending; keep 20; show "N more groups hidden". No "other" line: it would be
  wrong for avg/min/max.
- Empty `grp` (attribute missing on some series) renders as `(none)`.
- Under the chart, a legend table per group: avg, min, max, last over the plotted buckets (Go),
  and `n_series` (max across buckets).

### 5.4 Export to dashboard (single series)

"Export to dashboard" (requirement C3), built on the existing add-chart form, so no new endpoint:

- Offered only when `group_by` is empty and the kind is gauge, up/down sum, or (PR 3) counter
  rate. Otherwise the button is disabled with the reason ("grouped/histogram export: not yet").
- The page lists dashboards (`SELECT Id, Name FROM sobs_dashboards FINAL WHERE IsDeleted = 0
  ORDER BY Name`, as `handlers_data.go:42`) in a `<select>`. The form posts to `add_chart`
  (`/dashboards/<id>/charts`, `addChart`, `handlers_forms.go:1159`) with `title` (default
  `"<metric> <space>(<rollup>)"`, editable) and a hidden `chart_spec_json`. A one-line inline
  `onchange` sets `form.action` from the selected option's `data-action`, which Go fills with
  the path. `hx-boost="false"` as in `custom_dashboard_view.html:309`, because `addChart`
  redirects. The CSRF check is same-origin only (`auth.go:256`), so a same-origin form works.
- `chart_spec_json` = `defaultChartSpec("custom_echarts")` (`chart_spec.go:131`) with
  `sql.override_sql` replaced. Its mapping `points: {from: rows}` plots `[time, value]` pairs,
  so the export SQL must return **exactly** `time, value` in that order:
  `SELECT toDateTime(bucket_s) AS time, value FROM (<explorer query>) ORDER BY time`.
- **Same builder, relative window.** Don't hand-write a second query. The builder takes a
  `RelativeS int` field: when > 0, the upper bound becomes
  `toStartOfInterval(now(), INTERVAL <step> SECOND)` (floored, so the dashboard never plots a
  partial last bucket) and the lower bound that minus `INTERVAL ? SECOND`, instead of the parsed
  timestamps. Spec 02's `rateQuery` gets the same field in PR 3. Then
  `inlineArgs(sql, args)` replaces each `?` (outside single quotes) with a literal.
- **`validateChartQuery` will reject ordinary input.** `queryDenyRe` (`chart_spec.go:39`) scans
  the whole query, literals included, and `.`/`-` are word boundaries, so
  `http.request.method:DELETE`, a service `delete-worker` or a metric `x.create.count` all hit
  "disallowed keyword". `inlineArgs` renders a string with `sqlLiteral` (`handlers_misc.go:843`)
  unless that literal matches `queryDenyRe`; then it renders `unhex('<hex>')`. Numbers render
  with `strconv`. Run the final SQL through `compileChartSpec` server-side before showing the
  button; if it still fails, disable export and show the message.

## 6. PR 3 — counters and histograms

### 6.1 Counter rate

Call `counterRateSQL(rateQuery{Metric, From: sFrom, To: sTo, StepS, Service, AttrEq, GroupBy,
Space})` from spec 02 §B5 (signature amended this iteration to take explicit bounds and step).
Add `RelativeS` for export (§5.4). Same top-20, null-gap and legend handling as §5.3.

**Interleaving detector.** Even after spec 02 PR B, an SDK that sets no instance-identifying
resource attribute (`service.instance.id`, `host.name`, `k8s.pod.name`) leaves several
processes in one series. Return `countIf(last_v < prev_v)` per series alongside (or run a second
tiny query). If any series "resets" in more than 3 buckets of the window, show: "this counter
looks like several processes share one series; set `service.instance.id` or add the
`resourcedetection`/`k8sattributes` processor". ponytail: heuristic threshold; tune if noisy.

### 6.2 Histogram query

SQL reduces rows to one snapshot per series per bucket; Go does deltas, merging and quantiles.

```sql
SELECT toUnixTimestamp(toStartOfInterval(TimeUnixMs, INTERVAL ? SECOND)) AS bucket_s,
       ServiceName                                   AS svc,
       cityHash64(toString(Attributes))              AS sid,
       <grp expr>                                    AS grp,
       any(AggregationTemporality)                   AS temporality,
       argMax(ExplicitBounds, TimeUnix)              AS last_bounds,
       argMax(BucketCounts, TimeUnix)                AS last_counts,
       argMax(Count, TimeUnix)                       AS last_n,
       argMax(Sum, TimeUnix)                         AS last_sum,
       groupArrayIf(100)((ExplicitBounds, BucketCounts, Count, Sum),
                         AggregationTemporality = 1) AS delta_rows
  FROM otel_metrics_histogram
 WHERE MetricName = ? AND <W floored, from − lookback> [AND ServiceName = ?] [AND Attributes[?] = ? …]
 GROUP BY bucket_s, svc, sid, grp
 ORDER BY svc, sid, bucket_s
 LIMIT 50001
```

- Reads `max(stepS, 300 s)` before `sFrom` (the same lookback as `counterRateSQL`) so the
  first plotted bucket of a cumulative series has a previous snapshot. Those buckets are not
  plotted.
- **Row cap** 50 000 (series × buckets, ≈ 275 series at 181 buckets; ~20 MB of arrays at
  typical bucket counts). Hit → **don't plot**: a percentile over an arbitrary subset of series
  is wrong, not partial. Show "too many series: add a filter or a shorter window".
- chDB/driver check (in the chdb test): `rowMaps` must decode the `Array(Float64)`,
  `Array(UInt64)` and `Array(Tuple(Array(Float64), Array(UInt64), UInt64, Float64))` columns
  (`last_bounds`, `last_counts`, `delta_rows`) into Go slices. The whole Go pipeline depends on
  it; if tuples don't decode, return `delta_rows` as parallel arrays instead.
- Cumulative (temporality 2): per series, delta = `histDelta(cur, prev)` between consecutive
  buckets present; `Δcount = last_n − prev_n`, `Δsum = last_sum − prev_sum`; if
  `last_n < prev_n` it's a reset → use the current snapshot as the delta. A series' first
  bucket has no delta.
- Delta (temporality 1): the bucket's delta is `histMerge` of its `delta_rows` (≤ 100 per
  series per bucket; ponytail: rows beyond 100 are ignored, raise the cap if someone exports
  faster than step/100), `Δcount`/`Δsum` their sums.
- Per (group, bucket): `histMerge` the series deltas, then `histQuantile(q)`; avg =
  `ΣΔsum / ΣΔcount` (gap if 0); count_rate = `ΣΔcount / stepS`.

### 6.3 Histogram math (`go/cmd/sobs/metrics_hist.go`, pure Go)

```go
// hist is one explicit-bucket histogram: counts[i] covers (bounds[i-1], bounds[i]];
// counts[0] covers (-inf, bounds[0]], counts[len(bounds)] covers (bounds[len-1], +inf).
// Invariant: len(counts) == len(bounds)+1, bounds strictly increasing.
type hist struct {
	bounds []float64
	counts []float64
}

func histDelta(cur, prev hist) hist
func histMerge(parts []hist) hist
func histQuantile(q float64, h hist) (float64, bool) // false when the total is 0
```

Conventions (Prometheus `histogram_quantile`, chosen so results match what Prometheus/Grafana
users expect):

1. **Quantile.** `rank = q × total`. Find the first bucket `i` whose cumulative count ≥ rank.
   If `i` is the `+Inf` bucket, return the largest finite bound. Otherwise interpolate linearly
   inside `(lower, upper]`: `lower + (upper − lower) × (rank − cumBefore) / counts[i]`.
2. **Lowest bucket.** Its lower edge is `0` when `bounds[0] > 0`, otherwise the bucket is a
   point at `bounds[0]` (return `bounds[0]`).
3. **Merge.** Re-bin every part onto the sorted union of all finite bounds. A source bucket's
   count is split across the union buckets it overlaps in proportion to overlap width
   (uniform-within-bucket assumption). The lowest bucket uses rule 2's lower edge. A source's
   overflow bucket `(b_last, +Inf)` goes to the union's `+Inf` bucket. ponytail: a narrow grid
   merged with a wide one loses its overflow resolution; quantiles there clamp to the largest
   finite bound.
4. **Delta.** First, **reset**: if total(cur) < total(prev), return `cur` as-is. Otherwise,
   equal bounds → element-wise `cur − prev`. Different bounds (exp-converted rows, spec 02 §B2)
   → re-bin both onto the **common** bounds (values present in both). For an exponential scale
   change the coarser grid is a subset of the finer one, so this is exact. No common bounds →
   return `cur` as-is. Clamp negatives to 0.
5. A group/bucket with total 0 is a gap, not 0.

**Test vectors** (unit tests, exact values):

| # | Input | Expected |
|---|---|---|
| 1 | bounds `[10,100]`, counts `[5,4,1]` | p50 = **10**, p75 = **66.25**, p90 = **100**, p95 = **100** (in `+Inf` → largest bound) |
| 2 | merge A = `[10,100]`/`[0,10,0]` with B = `[50]`/`[10,0]` | union bounds `[10,50,100]`, counts `[2, 12.444…, 5.555…, 0]`; p50 = **35.714…** (`10 + 40 × 8/12.444…`) |
| 3 | delta, same bounds: prev `[1,2,0]`, cur `[3,5,1]` | `[2,3,1]` |
| 4 | delta, reset: prev `[1,2,0]`, cur `[1,0,0]` (total decreased) | `[1,0,0]` (cur as-is) |
| 5 | delta, scale change: prev bounds `[1,2,4,8]` counts `[0,1,1,1,0]`; cur bounds `[1,4,16]` counts `[0,3,2,1]` | common bounds `[1,4]`: prev → `[0,2,1]`, cur → `[0,3,3]`, delta **`[0,1,2]`** |
| 6 | merge-then-quantile vs average-of-quantiles: both bounds `[10,100]`; series A counts `[100,0,0]`, series B `[0,0,1]` | group p50 = **5.05** (merged: rank 50.5 of 101 in `(0,10]`), not 52.5 (mean of per-series p50s 5 and 100) |
| 7 | empty / total 0 | `(0, false)` → gap |

## 7. Go code layout

| File | Content |
|---|---|
| `go/cmd/sobs/handlers_metrics_explorer.go` (new) | `handleViewMetricsCatalog`, `handleViewMetricsExplorer` (state switch), one builder func per query returning `(sql string, args []any)`, allowlists, `parseAttrFilters`, top-N ranking, legend stats, `inlineArgs`, export spec building |
| `go/cmd/sobs/metrics_hist.go` (new, PR 3) | §6.3 |
| `go/cmd/sobs/metrics_query.go` | `counterRateSQL` from spec 02 PR B (+ `RelativeS` in PR 3) |
| `go/cmd/sobs/page_window.go` (create-or-reuse, spec 03 §3.5) | `pageWindow`, `seriesBounds`, `bucketAxis` (§2.2) |
| `go/cmd/sobs/urlmap_native.go` | two `endpointPaths` entries |
| `go/cmd/sobs/server.go` | two `s.route` lines |
| `templates/metrics_catalog.html`, `templates/metrics_explorer.html` (new) | §2.4 |

## 8. Tests

The golden replay doesn't cover new routes and FakeDB checks SQL text only, so each PR needs all
three layers (the spec 03 §7 pattern):

1. **Pure Go**: window/step and null-fill (no zero-fill); allowlist fallbacks; `parseAttrFilters`
   (first-colon split, missing colon, sorted order); top-20 ranking and ties; `inlineArgs`
   (quote in a value, `?` inside a quoted literal untouched, deny-word value → `unhex`);
   **feed the generated `chart_spec_json` into `compileChartSpec`** with a metric containing
   `'`, a scope value `DELETE`, and assert it compiles and selects `time, value` in that order;
   §6.3 vectors 1-7 (PR 3).
2. **FakeDB handler tests** rendering the real templates with non-empty rows for: catalog
   (with and without filters, limit notice), explorer picker state, single series, grouped,
   kind chooser, error → `error_msg`, POST → 405, unknown `rollup` → default. Assert no user
   value appears in SQL text (only in args).
3. **chdb execution test** (`//go:build chdb`, `go/cmd/sobs/metrics_explorer_chdb_test.go`), plus
   a `Dockerfile.ci` line (CI runs chdb tests only for `./goldenreplay/...` otherwise,
   `Dockerfile.ci:85-86`). Fixture and assertions:
   - Gauge, one service, two pods (different `k8s.pod.name` in `Attributes`), values 1 and 3 in
     the same minute → `space=avg` 2, `sum` 4, `max` 3; `group_by=k8s.pod.name` → 2 groups.
   - Catalog returns gauge/sum/histogram rows sorted by name **across** the union (proves the
     wrapper), `fp_series` and `last_seen` correct.
   - Info query `attr_keys` contains `k8s.pod.name`; `series` = 2.
   - A point stamped just before a non-boundary `now` is absent from the floored timeseries.
   - PR 3: counter vectors from spec 02 §B5 through the explorer path; a cumulative histogram
     with fixed bounds `[10,100]`, snapshots `[0,0,0]` → `[5,4,1]` one step apart → p50 = 10,
     p95 = 100, avg = Δsum/Δcount; a delta histogram with two rows in one bucket summed.
   - No alias shadowing: a `Value` filter in a scope still returns the expected rows.

Coverage floor 85.0 % (`go/COVERAGE_FLOOR`): layers 1 and 2 must cover the new files without the
chdb test.

## 9. Performance

- Explorer queries filter `MetricName = ?` and the window; the sort key is
  `(ServiceName, MetricName, AttrFingerprint, TimeUnixMs, TimeUnix)` and partitions are daily,
  so a 1 h window reads a small slice. `toString(Attributes)` per row is the main CPU cost;
  fine at single-node scale, and it's the price of per-instance identity without DDL.
- The catalog reads only cheap columns (§4). The 7-day length cap and the row guards bound the
  worst case. DB access is serialized: no page runs more than 3 queries (catalog 1; explorer:
  info 1, series 1, dashboards 1).
- ponytail: no caching. Add a 30 s per-URL cache only if the request log shows slow pages.

## 10. Deferred (and M7 sketch)

| Item | How, when |
|---|---|
| M7 timeshift ("compare to previous period") | Run the same builder with bounds shifted by `shift` and draw dashed. 1 d/1 w shifts need > 48 h raw data → after spec 02 D1/D2 rollups, or a higher `SOBS_RAW_METRICS_TTL_HOURS` |
| M7 arithmetic `a / b` | Two single-series builder calls, joined by `bucket_s` in Go, formula from a tiny allowlisted grammar (`+ - * /`, two operands). No SQL generation from user formulas |
| M7 top/bottom N as a param | the top-20 rule with `top=N`, `order=asc` |
| Multi-key group-by | `grp` becomes a tuple; ranking and legend unchanged |
| Grouped / histogram export to dashboard | needs a multi-series custom_echarts mapping (pivot top-N groups into columns at export time) and percentile SQL (not expressible with `quantile` on bucket arrays without a UDF) |
| Export to monitor | after spec 01 phase B (`metric` condition) |
| Attribute value suggestions | `groupUniqArray(50)(Attributes[?])` for a chosen key, on focus |
| Reading `*_pinned` tables | pinned rows are copies of raw rows: union needs dedup by `(ServiceName, MetricName, sid, TimeUnix)` (pattern: `v_otel_metrics_dedup` + `argMin(…, SourceRank)`, `handlers_incident.go:735`) |
| > raw-TTL history in the explorer | spec 02 D1/D2 rollups (DDL, X5 upgrade step) |
| Exemplars (M8) | not stored; P2 |

## 11. Acceptance criteria

- PR 1: `/metrics/catalog` lists every (metric, kind) with points in the window, with unit,
  description, data-point series count, services, points, last seen; filters and window
  round-trip through the URL; links open the explorer and the anomaly view.
- PR 2: picking a gauge shows one line (or one per group, top 20) with the chosen rollup and
  space aggregation; scope by `service` and `attr`; empty buckets are gaps; export adds a
  working chart to the chosen dashboard and the chart renders there.
- PR 3: a counter shows per-second rate summed across pods (spec 02's two-pod vector = 2.0/s);
  a histogram shows p50…p99/avg/count rate matching §6.3 and the chdb vectors; the interleaving
  notice appears for a shared series.
- Metrics nav item active on both pages (full load and hx-boost).
- `go test ./goldenreplay/...` (chdb) green **without** a re-capture; `git diff --stat main --
  templates/` lists only the new templates; no change to `aiActionPageTemplates`.
- Unit + FakeDB + chdb tests pass; the chdb test runs in CI; coverage ≥ 85.0 %.
