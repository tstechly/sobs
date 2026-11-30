# Spec 02 — OTLP ingest fidelity (T18, M1, M2, M3 query side, M4 storage side)

Gap rows: **T18**, **M1**, **M2**, **M3**, storage side of **M4** in
[03_GAP_MATRIX.md](../03_GAP_MATRIX.md). Priority P0 · Effort S + M · **Two independent PRs**:

| PR | Covers | Effort | Expected golden impact |
|---|---|---|---|
| **A — span fidelity** (land first) | T18 (+ scope name/version on logs) | S | none expected (replay confirms) |
| **B — metric fidelity** | M1, M2, M3 read-time rate helper, M4 storage contract | M | none expected (replay confirms) |

Nothing needs PR A to compile. Spec 01's `apm` type matches root spans only without it (the
roadmap lands PR A first so `apm` ships without a warning), and spec 08 PR 2 shows no events or
links. Specs 03, 05, 07 and 08 PR 1 work before it (root spans only, no HTTP inferred nodes) and
become complete when it lands, with no code change; spec 10 PR 3's error types need it to be
meaningful. PR B is a hard prerequisite for spec 04 PR 3 (counter rates, histograms). Env scoping on
metrics (spec 10 PR 2) matches nothing before it, because resource attributes aren't on metric
rows yet (spec 10 §2). It also fixes spec 01's `rate` aggregation for
multi-instance services. Full graph: [04_IMPLEMENTATION_ROADMAP.md](../04_IMPLEMENTATION_ROADMAP.md).

Prompt: [prompts/02_otlp_ingest_fidelity.md](../prompts/02_otlp_ingest_fidelity.md).

## Why

| # | What's wrong | Evidence |
|---|---|---|
| T18 | `SpanKind` comes from a `span.kind` **attribute**, else `INTERNAL`. The OTLP `kind` field is ignored, so almost every SDK span is stored as `INTERNAL`. `Events`/`Links` are never written. `StatusMessage` comes from a `status.message` attribute, not the OTLP `status.message` field. `ScopeName`/`ScopeVersion`/`TraceState` are always `""`. | `ingestOTLPTraces` (`go/cmd/sobs/otlp_ingest.go:300-447`), row literal at `:346-354` |
| T18-err | ERROR spans emit a synthetic `otel_logs` row (`EventName='exception'`). It reads `exception.*` from span **attributes**. OTel SDKs record exceptions as a span **event** named `exception` with those attributes, so type and stack are lost and the message falls back to the span name. | same function, `:380-406` |
| logs | `ScopeName`/`ScopeVersion` are hard-coded `""` for logs too. | `ingestOTLPLogs` row literal `:255-263` |
| M1 | Exponential histograms and summaries become **one gauge row with `Value=0`, empty attributes, timestamp `now()`**. That is silent data corruption, and the row is still counted as accepted. | `ingestOTLPMetrics` `else` branch `:521-533` |
| M2 | Metric resource attributes are read only for `service.name`. Rows carry data-point attributes only. `host.name`, `k8s.pod.name`, `k8s.namespace.name`, `service.version`, `deployment.environment` are lost. | `ingestOTLPMetrics` `:465-488` (`base` closure) |
| M2-k8s | Existing readers already expect `k8s.*` keys in metric `Attributes`: the k8s status page (`k8s_status.go:382,417`) and the raw-window pin filter (`background_tasks.go:108-113`). The shipped collector config (`k8s/otel-k8s-daemonset.yaml:19-28`) enables the `kubernetesAttributes` preset. That preset's `k8sattributes` processor adds `k8s.*` as **resource** attributes, which SOBS drops. So the non-Prometheus branch of `/k8s` likely finds no namespaces or nodes. *Expected from the processor's documented behaviour; not reproduced here, so verify with a real collector.* | as cited |
| M3 | No correct counter rate exists anywhere. `mv_otel_metrics_1m_sum` takes `avgState(Value)` of **cumulative** values (`schema.sql:217-228`). Spec 01's `rate` sketch groups by `AttrFingerprint` only. Pods with identical data-point attributes therefore interleave their cumulative values, so `argMax − argMin` is garbage. | `schema.sql:217-228`; spec 01 §Phase B `rate` SQL |
| M4 | Bucket arrays exist only in the raw `otel_metrics_histogram` rows. The 1-min rollup keeps `avg(Sum/Count)` only (`schema.sql:231-242`). Raw tables keep 48 h by default (`metrics_retention.go:33`, `SOBS_RAW_METRICS_TTL_HOURS`). | as cited |

## The constraint that drives the design: no DDL reaches existing stores

`ensureSchema` (`go/cmd/sobs/schema.go:16-31`) applies `schema.sql` **only when `otel_logs` is
missing**. It is a strict no-op on every existing production store and on the golden fixture
(`go/testdata/fixtures/base.tar.gz` is a pre-built chDB directory). No migration mechanism
exists. Editing `schema.sql` reaches fresh installs only.

So this spec is **zero-DDL**: no new tables, columns, views, or materialized views. Everything
fits the existing columns: `Events`/`Links`/`Scope*` already exist on `otel_traces`
(`schema.sql:24-54`). Merged attributes go in the existing `Attributes` map. Exponential
histograms go in the existing `otel_metrics_histogram` table, and summaries in the existing
gauge/sum tables. Deferred items that genuinely need DDL are listed under "Deferred" with the
upgrade-step pattern they would need.

Traps to keep in mind (for this spec and for later ones):
- A new table, if ever added, must also go in `writableTables` (`go/internal/store/chdb.go:192`).
  It must **not** go in the DM prune lists: the captured success message counts the tables,
  "always 6" (`dm_prune.go:51-56`). Its parts also appear in `/settings/data-management`
  stats (`buildDBStats`, `handlers_datamgmt.go:118-160`).
- `/api/query/schema` and the table explorer read live `system.columns`
  (`query_introspect.go:66-83`) for allowlisted tables (`handlers_pages.go:628-635`). A schema
  change made only in `schema.sql` therefore doesn't change captured bytes, because the
  fixture store never re-runs it. An upgrade `ALTER` that runs under `cfg.Parity` would.

## Non-goals

- No new storage objects (see above). No rework of `otel_metrics_1m_agg` or its materialized
  views.
- `AttrFingerprint` does **not** change. It stays the hash of data-point attributes only
  (`attrFingerprint`, `otlp_ingest.go:197-217`). Changing it would orphan every
  `sobs_anomaly_rules` row and saved chart keyed by fingerprint.
- No histogram-percentile query or UI. That is spec 04, which consumes the contract defined
  under "M4" below.
- No OTLP/gRPC (gap X1). No `observedTimeUnixNano` handling for logs (new matrix row L14).

## PR A — span fidelity (T18)

All edits are in `ingestOTLPTraces` and `ingestOTLPLogs` (`otlp_ingest.go`). Add helpers in
the same file.

### A1. Span kind

```go
// otlpSpanKind maps the OTLP span kind to SOBS's upper-case convention
// (INTERNAL/SERVER/CLIENT/PRODUCER/CONSUMER; see ai_llm.go:96, ai_emit.go:92).
// Order: OTLP `kind` field → legacy `span.kind` attribute → "INTERNAL".
func otlpSpanKind(kind any, attrFallback any) string
```

- Numeric `kind` (protobuf goes through `protojson` with `UseEnumNumbers: true`,
  `otlp_proto.go:26-45`, and the OTLP/JSON spec uses integers): `1→INTERNAL, 2→SERVER,
  3→CLIENT, 4→PRODUCER, 5→CONSUMER`. `0`, absent, or out of range → fallback.
- String `kind` (some JSON exporters send enum names): accept `"SPAN_KIND_SERVER"` and
  `"SERVER"`, case-insensitively. Strip the `SPAN_KIND_` prefix and check the result is one of
  the five names, else fallback.
- Fallback: `toStr(attr)`, upper-cased if it is non-empty, else `"INTERNAL"`. **Upper-casing
  the attribute is a behaviour change**: the current code stores it verbatim. If replay shows
  a captured diff from it, keep the attribute verbatim instead. The captured ingest payload
  carries no `span.kind`, so no diff is expected.

### A2. Status message, trace state, scope

- `StatusMessage`: `toStr(status["message"])`. If that is empty, use the old
  `spanAttrs["status.message"]`.
- `TraceState`: `toStr(m["traceState"])`.
- `ScopeName`/`ScopeVersion`: from `so["scope"].(map)["name"|"version"]`. Add a helper
  `otlpScopeNameVersion(so)` next to `otlpScopeAttrs` (`otlp_ingest.go:574`). Use it in
  **both** traces and logs. Logs currently hard-code `""` at `:260`.

### A3. Events and links

OTLP span JSON: `events[]{timeUnixNano, name, attributes[]}`,
`links[]{traceId, spanId, traceState, attributes[]}`.

Build parallel arrays:

| Column | Value per element |
|---|---|
| `Events.Timestamp` | the event time formatted as a DateTime64(9) string, e.g. `time.Unix(0, ns).UTC().Format("2006-01-02 15:04:05.000000000")`. `chDateTimeKeys`/`normalizeCHTimestamp` (`mutation_helpers.go:211-268`) only touch top-level keys, so format explicitly. |
| `Events.Name` | `toStr(name)` |
| `Events.Attributes` | `otlpStringifyAttrs(otlpKVList(attributes))` |
| `Links.TraceId` / `Links.SpanId` | `otlpHexID(…, 32)` / `otlpHexID(…, 16)` |
| `Links.TraceState` | `toStr(traceState)` |
| `Links.Attributes` | stringified attributes as above |

**The insert shape is unproven.** `/v1/ai` writes `"Events": {"Timestamp": [], "Name": [],
"Attributes": []}` (`handlers_v1_ingest.go:213`). Nothing proves ClickHouse accepts that shape:
`chdb.go` sets no `input_format_import_nested_json`. The arrays are empty, so a silently
skipped unknown field would look identical. There are two candidate shapes:

1. **dotted keys**: `"Events.Timestamp": [...], "Events.Name": [...], "Events.Attributes": [...]`.
   This matches the flattened `Nested` columns under the default `flatten_nested=1`.
2. **object form**, as `/v1/ai` writes it today.

Decide with the chdb round-trip test below. Insert one span with two events and one link, read
back `Events.Name`, `length(Events.Timestamp)`, `Links.SpanId`, and
`Events.Attributes[1]['exception.type']`, and assert the values. Use whichever shape passes;
prefer (1). Do **not** add store-level settings. If (2) turns out to be silently ignored, also
fix `/v1/ai` to the same shape (same PR, one line). Its arrays are empty, so no bytes change.

Spans with no events or links must write empty arrays. Keep the column set identical for all
rows in one `INSERT`.

### A4. Synthetic error row prefers the `exception` event

In the `ERROR` branch (`:382-406`), find the first event whose `name == "exception"`. Take
`exception.type`, `exception.message`, and `exception.stacktrace` from **its** attributes first.
Then fall back to today's chain unchanged: span attrs `exception.type` → `"SpanError"`; span
attrs `exception.message` → `error.message` → span name; span attrs `exception.stacktrace`.
Use the event's timestamp only if you need one; the row keeps the span `Timestamp` (unchanged).

### A — golden impact (expected none; replay decides)

- All 9 captured `otlpingest` cases were read (`go/testdata/manifest.json` ≈ lines
  8007-8247). That covers the JSON cases, the protobuf `body_b64` cases (decoded by field
  tag), and the gzip/deflate cases (decompressed). No span carries `kind` (no field-6 tag in
  the proto span), `events`, `links`, a status message, `traceState`, or a `scope` object. No
  log record carries a scope. Traces respond `{"accepted": n}`. With the fallbacks above,
  every pre-existing column value is identical; the only addition is empty `Events.*`/`Links.*`
  arrays.
- `go/testdata/fixtures/seeds.tar.gz` contains no OTLP payloads (0 matches for
  `resourceSpans|resourceMetrics|exponentialHistogram|"summary"|"kind"` across the whole
  archive, checked by streaming it with `tar -xzOf … | grep -c`).
- The fixture store is pre-built, so pages reading it don't change.
- If replay shows a diff anyway, it will be in the `otlpingest` profile. Fix the code to keep
  the old bytes unless the diff is the point of the change, then re-capture and list the
  routes in the PR.

### A — tests

- **Unit (FakeDB)**, in a new `otlp_ingest_fidelity_test.go`. `storetest.FakeDB.Inserts`
  records every inserted row (`go/internal/store/storetest/fake.go:10-40`). Cover:
  - kind mapping: table test over `0,1..5,6,"SPAN_KIND_CLIENT","server",nil` × attribute
    present/absent.
  - status message from field, with attribute fallback.
  - scope name/version on spans **and** logs.
  - events/links arrays have equal lengths and hex ids.
  - error row takes type/message/stack from an `exception` event, and keeps the old chain
    when there is no event.
  - the existing captured payload produces a row map **identical on every pre-existing key**
    (copy the payload from the manifest). The only new keys are the empty `Events.*`/`Links.*`
    arrays.
- **chdb round-trip (`//go:build chdb`)** in `go/cmd/sobs`, in the same file family as
  spec 00's `TestBuilderSQLExecutes`. Create a temp store, apply `schemaSQL`, call
  `ingestOTLPTraces` with a span that has `kind=2`, two events (one `exception`), and one
  link. Then `SELECT SpanKind, StatusMessage, ScopeName, Events.Name, Links.SpanId FROM
  otel_traces`. Assert `SERVER`, the event names, and the link id. Name it `TestOTLPIngestRoundTrip`
  and add it to the `Dockerfile.ci` `-tags chdb` line that spec 00 introduces (`-run
  'TestBuilderSQLExecutes|TestOTLPIngestRoundTrip'`). If spec 00 hasn't landed, add the line
  yourself, as described there.

## PR B — metric fidelity (M1, M2, M3, M4 contract)

### B1. M2 — merge resource attributes into `Attributes`

In the `base` closure (`otlp_ingest.go:474-489`):

```go
"Attributes":      otlpStringifyAttrs(mergeAttrs(resNoService, scopeAttrs, dpAttrs)),
"AttrFingerprint": attrFingerprint(dpAttrs), // unchanged: data-point attrs only
```

- `resNoService` = resource attributes minus `service.name`. That value already lives in
  `ServiceName`, and excluding it keeps the captured ingest payload (resource =
  `service.name` only) byte-identical. `scopeAttrs` = `otlpScopeAttrs(so)`, which the metrics
  loop doesn't read today. Merge order is resource → scope → data point, so data-point keys win.
  That is the same convention as spans (`:340`) and logs (`:261`).
- **Series identity.** `AttrFingerprint` stays data-point-only, so existing anomaly rules and
  charts keep matching. Pods with identical data-point attributes still share a fingerprint,
  and the 1-min rollup and anomaly view keep averaging across them, as today. Read-time
  queries that need per-instance series (rate below, percentiles in spec 04) partition by the
  **full** attribute map: `cityHash64(toString(Attributes))`. The map is inserted from Go's
  `encoding/json`, which sorts keys (`chdb.go:213-223`), so `toString` is deterministic for
  rows written by this code.
- Ceiling: with `extractAllPodLabels: true`, every metric row carries all pod labels.
  `// ponytail: resource attrs duplicated per row (ZSTD absorbs most of it); add an allowlist
  of resource keys if storage per row grows past what the 1 GB target tolerates.`
- Expected wins with no other code change: `/k8s` (non-Prometheus branch) and raw-window
  pinning by namespace/node start matching collector-shipped data. Spec 01's `metric`
  `attr_key` filter and the builder can filter by `host.name`/`k8s.pod.name`. Remove the
  "data-point attributes only" UI hint that spec 01 asks for once this lands.

### B2. M1 — exponential histogram → explicit buckets in `otel_metrics_histogram`

Add a branch `else if eh, ok := m["exponentialHistogram"].(map[string]any)` before the final
`else`. For each data point, build a `histogram` row exactly as the explicit branch does
(`:508-520`), with `Count`, `Sum`, and `AggregationTemporality` from the data point/metric.
Compute buckets with:

```go
// expHistToExplicit converts one OTLP exponential-histogram data point to explicit buckets.
// Positive bucket i (index k = offset+i) covers (base^k, base^(k+1)], base = 2^(2^-scale).
// Explicit bucket j covers (bounds[j-1], bounds[j]]; the first is (-inf, bounds[0]], the last
// (bounds[n-1], +inf).
// ponytail: negative buckets are folded into the first bucket, so percentiles of negative
// values are wrong; split them out when someone sends negative distributions.
func expHistToExplicit(dp map[string]any) (bounds []any, counts []any) {
	scale := float64(otlpInt(dp["scale"]))
	pos, _ := dp["positive"].(map[string]any)
	neg, _ := dp["negative"].(map[string]any)
	off := otlpInt(pos["offset"])
	pc := otlpIntList(pos["bucketCounts"])
	low := otlpInt(dp["zeroCount"])
	for _, c := range otlpIntList(neg["bucketCounts"]) { low += c.(int64) }
	counts = append(append([]any{low}, pc...), int64(0))
	for i := 0; i <= len(pc); i++ {
		bounds = append(bounds, math.Exp2(float64(off+int64(i))*math.Exp2(-scale)))
	}
	return bounds, counts
}
```

This sketch is uncompiled. Invariants to unit-test: `len(counts) == len(bounds)+1`,
`sum(counts) == count` for well-formed input, and bounds strictly increasing. Check scale 0
(base 2), a positive scale, and a negative scale. With no positive buckets you get one bound
`2^(off·2^-scale)` and counts `[low, 0]`.

Why convert instead of adding a table: the zero-DDL constraint. The existing 1-min histogram
MV (`avg(Sum/Count)`), the anomaly views, the pinned-window copy (`background_tasks.go:118-128`),
retention, and DM prune all handle these rows unchanged. The cost is that bounds vary per data
point, even **within one series**. A cumulative exp-histogram can change offset, length, and
scale between consecutive exports. So a percentile merge must cope with heterogeneous bounds,
and cumulative deltas must align buckets **by bound value**, not by array index (see §B6).
That is spec 04's job. It needs heterogeneous merging anyway for explicit histograms from
different SDKs.

### B3. M1 — summary → quantile gauges + `_sum`/`_count` counters

Add a branch `else if su, ok := m["summary"].(map[string]any)`. For each data point:
- one **gauge** row per `quantileValues[]{quantile, value}`. Use the same `MetricName`. The
  data-point attributes gain `"quantile": formatPyNumber(q)` **before** both the attribute map
  and `AttrFingerprint` are computed, so each quantile is its own series. Value = `value`.
- one **sum** row `MetricName = name + "_sum"` (value `sum`) and one `name + "_count"` (value
  `count`), with `IsMonotonic=1` and `AggregationTemporality=2` (OTLP summaries are cumulative).

This is the Prometheus exposition convention, so users of `rate(x_count)` find what they
expect. The `base` closure takes `dp`; refactor it minimally to take `(dp, dpAttrs, value)`,
or pass a copied `dp` with an extra attribute. Pick the smaller diff.

### B4. M1 — unknown metric types are dropped, not faked

Replace the remaining `else` with: skip and don't count. A metric with no recognised data
field writes nothing. `// ponytail: silent drop; add a per-name log line if users report
missing metrics.` The `accepted` count stays "rows written". No captured case sends an
unknown type: `manifest.json` has 0 `exponentialHistogram`/`"summary"` matches, and its
metrics ingest case is gauge-only.

### B5. M3 — read-time counter rate helper (shared by specs 01 and 04)

A new file `go/cmd/sobs/metrics_query.go` with one builder:

```go
// rateQuery describes one counter-rate read. Spec 01's evaluator passes From = now − window,
// To = now, StepS = 60, Space = "sum"; spec 04's explorer passes its page window and step.
// (Amended in iteration 5: the first draft took windowMin and always ended at now(), which the
// explorer can't use. Neither caller exists yet, so this is the only signature.)
type rateQuery struct {
	Metric   string
	From, To time.Time         // caller floors both to StepS; SQL reads [From − lookback, To)
	StepS    int               // bucket width in seconds
	Service  string            // "" = all services
	AttrEq   map[string]string // equality scope, iterated in sorted key order
	GroupBy  string            // "" | "service" | attribute key (passed as an arg)
	Space    string            // sum | avg | min | max, from an allowlist; default sum
}

// counterRateSQL returns SQL + args for a per-bucket per-second rate of a monotonic sum,
// computed per instance series (full Attributes hash), then space-aggregated per group.
// lookback = max(StepS, 300 s) before From, so the first bucket has a previous point even when
// the export interval is as long as the step (60 s step, 60 s export interval).
// A partial last bucket under-reports delta-temporality rates (Σ/StepS), hence the floored To.
// ponytail: reads raw otel_metrics_sum, so the ceiling is SOBS_RAW_METRICS_TTL_HOURS (48 h
// default); add a last-value-per-minute rollup (Deferred D1) when explorer windows > 48 h
// matter.
func counterRateSQL(q rateQuery) (string, []any)
```

SQL sketch, **unexecuted**:

```sql
WITH pts AS (
  SELECT ServiceName, MetricName, Attributes,
         cityHash64(toString(Attributes))                    AS series,
         toStartOfInterval(TimeUnixMs, INTERVAL ? SECOND)    AS bucket,     -- StepS
         argMax(Value, TimeUnix)                             AS last_v,
         max(TimeUnix)                                       AS last_ts,
         sum(Value)                                          AS delta_sum,
         any(AggregationTemporality)                         AS temporality
    FROM otel_metrics_sum
   WHERE MetricName = ? AND IsMonotonic = 1
     AND TimeUnixMs >= parseDateTime64BestEffort(?, 9)                     -- From − lookback
     AND TimeUnixMs <  parseDateTime64BestEffort(?, 9)                     -- To
     [AND ServiceName = ?] [AND Attributes[?] = ? ...]
   GROUP BY ServiceName, MetricName, Attributes, series, bucket
),
lagged AS (
  SELECT *,
         lagInFrame(toNullable(last_v))  OVER w AS prev_v,
         lagInFrame(toNullable(last_ts)) OVER w AS prev_ts
    FROM pts
  WINDOW w AS (PARTITION BY ServiceName, MetricName, series ORDER BY bucket
               ROWS BETWEEN 1 PRECEDING AND CURRENT ROW)
)
SELECT toUnixTimestamp(bucket) AS bucket_s,
       <group expr or ''> AS grp,                          -- '' | ServiceName | Attributes[?]
       <space>(if(temporality = 1,                         -- sum|avg|min|max from the allowlist
              delta_sum / ?,                               -- StepS
              if(last_v >= prev_v, last_v - prev_v, last_v)            -- reset → since-reset value
                / greatest(dateDiff('millisecond', prev_ts, last_ts) / 1000.0, 1.0)
       )) AS value,
       count() AS n_series
  FROM lagged
 WHERE bucket >= parseDateTime64BestEffort(?, 9)           -- From
   AND (temporality = 1 OR prev_v IS NOT NULL)            -- first cumulative point has no delta
 GROUP BY bucket_s, grp
 ORDER BY bucket_s, grp
```

Notes for the implementer:
- **Validate on chDB.** Check: `GROUP BY` on a `Map` column (if rejected, group by `series`
  and take `any(Attributes)`), `lagInFrame` on `Nullable` returning `NULL` for the first row,
  and `dateDiff` on `DateTime64`. The window filter must stay in the outer query: window
  functions run after `WHERE`.
- All user values go in as `?` args. `GroupBy` is an attribute **key** passed as an arg to
  `Attributes[?]`, never interpolated. `Space` picks a function name from a Go allowlist
  (`sum`, `avg`, `min`, `max`) and is the only token spliced into the text. Iterate `AttrEq` in
  **sorted key order**. Go map order is random, so an unsorted loop makes the SQL text and the
  args order flaky in tests.
- Bucket on `TimeUnixMs` (DateTime) so the filter prunes partitions (`PARTITION BY
  toDate(TimeUnixMs)`); `TimeUnix` stays the tiebreak inside `argMax`.
- **Fix spec 01's `rate`** to call this helper and reduce over the window
  (`avg(value)` across buckets, or `sum(increase)/window` if you also return increases). Edit
  spec 01's evaluator SQL in the same PR if spec 01 phase B has landed. Otherwise spec 01's
  implementer uses this helper.

### B6. M4 — storage contract for spec 04 (no code in this PR beyond B2)

Spec 04 builds percentiles on this contract:
- Raw `otel_metrics_histogram` rows hold explicit buckets (native, or converted by B2) for
  `SOBS_RAW_METRICS_TTL_HOURS`. Pinned windows keep them longer.
- Per-instance series = `(ServiceName, MetricName, cityHash64(toString(Attributes)))`.
- `AggregationTemporality = 2` (cumulative, the SDK default) needs **per-series bucket
  deltas** with the same lag/reset logic as B5: `Count < prev Count` → reset → use the row
  as-is, and drop the first row per series. `lagInFrame` on `Array(UInt64)` can't be
  `Nullable`. Detect the first row with `row_number() OVER w = 1`.
- Element-wise `cur − prev` on `BucketCounts` is valid **only when `ExplicitBounds` are
  equal**. That always holds for native explicit histograms with a fixed SDK config. It does
  **not** hold for exp-converted rows: offset, length, and scale drift between exports.
  Compute those deltas in Go after aligning on bound values. Same scale with a different
  offset puts both on the same grid, so shift by index. A different scale means the coarser
  grid's bounds are an exact subset of the finer grid's, so re-bin the finer histogram into
  the coarser one before subtracting.
- Bounds differ across series and across exp-converted points. The merge must work on
  `(lower, upper, count)` triples, not on equal-length arrays.
- Resource-only identity: kubeletstats/hostmetrics-style metrics often have **no** data-point
  attributes. Every pod of such a metric then shares one `AttrFingerprint`. So any scope or
  group-by on a resource attribute (`host.name`, `k8s.pod.name`) must read the raw tables.
  `v_otel_metrics_1m` and the anomaly drilldown average those pods together.

## Deferred (needs DDL, so it also needs an upgrade step)

| # | What | Why deferred | How, when needed |
|---|---|---|---|
| D1 | Counter rollup (last value per minute per instance) for > 48 h rate | MVs see only the inserted block, so they can't compute deltas. `otel_metrics_1m_agg` is allowlisted (a schema change there is captured). No upgrade path exists. | New, non-allowlisted `AggregatingMergeTree` table `(…, series, minute) argMaxState(Value, TimeUnix)` + MV, created by a new `applySchemaUpgrades()` next to `applyRawMetricsRetention` (`server.go:83`): idempotent `CREATE … IF NOT EXISTS`, skipped under `cfg.Parity`, failures logged. Fills going forward only; no backfill. Ingest code must not depend on it. |
| D2 | Bucket rollup for > 48 h percentiles | same | same pattern, `sumForEachState` of per-minute bucket deltas computed at **read** time from D1-style last-value arrays |
| D3 | Separate `ResourceAttributes` column on metric tables (OTel-exporter layout) | B1 covers the use cases with zero DDL. A new column touches 6 tables, the pinned-copy `selectCols`, `v_otel_metrics_dedup`, and captured `/api/query/schema` (if the ALTER runs under parity) | `applySchemaUpgrades` + `ALTER TABLE … ADD COLUMN IF NOT EXISTS` |
| D4 | Fix `v_otel_metrics_1m`/anomaly for cumulative counters (anomaly on rate, not on the cumulative value) | Changes captured anomaly pages (the fixture has `sum` rows). Needs D1. | After D1, re-capture |

## PR B — golden impact (expected none; replay decides)

- The 4 captured metrics ingest cases are: JSON gauge, proto gauge, proto sum+histogram
  (`post__v1_metrics__proto_sum_hist`), and deflate JSON gauge. Each has a resource with only
  `service.name` and no `scope` object. All use recognised types, so B4 doesn't change their
  `accepted` count. None sends an `exponentialHistogram` or a `summary`. B1 excludes
  `service.name`, so `Attributes` is unchanged.
- `counterRateSQL` is new code with no route yet. Spec 01/04 routes call it.

## PR B — tests

- **Unit (FakeDB)**:
  - B1: resource `host.name` and scope attributes appear in `Attributes`, `service.name` does
    not, `AttrFingerprint` equals the old data-point-only value, and data-point keys win
    collisions.
  - B2: `expHistToExplicit` invariants (above), a row goes to `otel_metrics_histogram`, and
    no gauge row is written.
  - B3: summary with quantiles 0.5/0.99 → 2 gauge rows with distinct fingerprints plus
    `_sum`/`_count` sum rows (`IsMonotonic=1`, temporality 2).
  - B4: an unknown type writes nothing.
  - The captured gauge payload produces exactly the old row map.
  - `counterRateSQL` SQL-text and args (placeholders only, no interpolated values).
- **chdb execution (`//go:build chdb`)**, `TestCounterRateSQL`, added to the same
  `Dockerfile.ci` line. Insert numeric vectors and assert:
  1. Two pods, same data-point attrs, different `host.name` (resource). A: 60 → 120 over 60 s;
     B: 1000 → 1060 over 60 s. Summed rate = **2.0/s**. Spec 01's original per-fingerprint
     `argMax − argMin` gives a wrong value on this data. Say so in a test comment.
  2. Reset: 100 → 10 within one series → increase 10, not negative.
  3. Delta temporality: three points of 30 in one minute → 1.5/s.
  4. First cumulative point alone → no row.
  Also run `TestOTLPIngestRoundTrip`-style ingest of an exp-histogram and a summary, then
  `SELECT` them back.
- Coverage floor (85.0 %) must hold.

## Acceptance

1. An OTLP span with `kind=2` is stored as `SERVER`. `status.message` → `StatusMessage`.
   Scope name/version are stored on spans and logs. Events and links can be read back with
   `Events.Name`/`Links.SpanId`.
2. An ERROR span whose exception is recorded as an event produces an `otel_logs` exception row
   with the event's type, message, and stack.
3. Exponential-histogram data points land in `otel_metrics_histogram` with real counts.
   Summaries land as quantile gauges plus `_sum`/`_count`. No `Value=0` fallback rows remain.
4. A metric sent with resource `host.name=h1` is queryable as `Attributes['host.name']='h1'`.
   Its `AttrFingerprint` is unchanged versus before the PR.
5. `counterRateSQL` passes the four chdb vectors.
6. `TestGoldenCorpus` passes **without** re-capture for both PRs, or the PR lists every changed
   route with the reason.
