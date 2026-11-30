# Spec 00 — Quick fixes (X2, X3, chart "percentiles")

Gap rows: **X2**, **X3**, chart-side part of **M4** in [03_GAP_MATRIX.md](../03_GAP_MATRIX.md).
Priority P0 · Effort S · Touch `mod` → **one** golden re-capture for all three.
Prompt: [prompts/00_quick_fixes.md](../prompts/00_quick_fixes.md).

## Why

Three small defects make SOBS look broken:

| # | What's wrong | Evidence |
|---|---|---|
| X2 | Traces help says the regex matches "span name and attributes". The code matches `SpanName` only. | `templates/traces_help.html:58`; `handleViewTraces` → `appendRegexExpressionClauses(…, "SpanName", …)` (`go/cmd/sobs/handlers_pages.go:2867`) |
| X3 | Chart builder with `source_view = otel_traces` filters and buckets on `TimestampTime`. `otel_traces` has no such column; it only has `Timestamp DateTime64(9)` (`schema.sql:24-54`). Every traces builder chart should fail at query time. | `compileBuilderSQL`, `case "otel_traces"` (`go/cmd/sobs/chart_builder_sql.go:178-184`) |
| M4-chart | Template `time_series_percentiles` labels `baseline_upper` (mean + 3σ) as `p95` and `greatest(baseline_upper, value)` as `p99`. These are not percentiles. It is also the **default** template (`chart_spec.go:297`, `handlers_mutations2.go:330`, `custom_dashboard_view.html:1445,1551`). | `compileBuilderSQL`, `case "time_series_percentiles"` (`chart_builder_sql.go:211-214`) |

## Non-goals

- Do not make the traces regex match attributes. Attribute search is spec 05 (`key:value`
  query compiler).
- Do not add true latency/histogram percentiles. Those need bucket merging (spec 02) or a
  latency source (specs 03/04). This spec only makes the existing template honest.
- Do not rename `time_series_percentiles` or its `p95`/`p99` columns. `chart_render.go:17`
  binds by those column names (`{"time":0,"value":1,"p95":2,"p99":3}`), and saved
  dashboards store the template id.

## Design

### X2 — fix the doc, not the code

`templates/traces_help.html:58`: replace "Regex pattern matched against span name and
attributes." with "Regex pattern matched against the span name." Leave the code alone.

### X3 — use the column that exists

In `compileBuilderSQL`, `case "otel_traces"`:

```go
whereParts := []string{"Timestamp >= now() - INTERVAL " + wh + " HOUR"}
...
return countPerMinuteSeries("toStartOfMinute(Timestamp)", "otel_traces", ...)
```

`Timestamp` is the partition/order key (`PARTITION BY toDate(Timestamp)`), so the filter still
prunes partitions. The `otel_logs` branch is correct (`otel_logs` has `TimestampTime`). Don't
touch it.

### M4-chart — make p95/p99 real rolling percentiles of the plotted series

Keep the column contract. Compute both columns as **rolling percentiles of `value` over the
same trailing 60-point window the baseline already uses**:

```sql
WITH series AS (<seriesSQL>)
SELECT
  time,
  value,
  quantile(0.95)(value) OVER (ORDER BY time ROWS BETWEEN 59 PRECEDING AND CURRENT ROW) AS p95,
  quantile(0.99)(value) OVER (ORDER BY time ROWS BETWEEN 59 PRECEDING AND CURRENT ROW) AS p99
FROM series
ORDER BY time
LIMIT <limit>
```

Meaning: "p95 = the 95th percentile of this series' last 60 points (≈ the last hour at 1-min
resolution)". That is a true percentile and matches the window used everywhere else
(`scoredTail`, `v_otel_metrics_anomaly`).

- **Validate on chDB first.** ClickHouse accepts any aggregate function as a window function,
  but confirm `quantile(...)(...) OVER (... ROWS BETWEEN ...)` runs on the pinned kernel
  (`versions.env`). If it doesn't, fall back to
  `arrayReduce('quantile(0.95)', groupArray(value) OVER (…))`.
- Update the chart-editor help (`/dashboards/help/chart-editor`, captured) with one sentence
  saying what p95/p99 mean for this template. Find the text by grepping the template for the
  template id or "p95". If no help text mentions the template, add none.

## Golden corpus impact (all `mod` — batch into ONE re-capture)

| Change | Captured route(s) that change |
|---|---|
| X2 | `get__traces_help` (`/traces/help`) |
| X3 | `post__api_dashboards_spec_compile__tmpl_derivedsignal_traces` (`/api/dashboards/spec/compile` returns the compiled SQL verbatim; `go/testdata/manifest.json:5266`) |
| M4-chart | every captured compile/preview case whose `template_id` is `time_series_percentiles`, plus specs that default to it. Find them with `grep -n time_series_percentiles go/testdata/manifest.json`, then let the replay diff list the rest. |

Re-capture: `CHDB_LIB_PATH=… SOBS_GOLDEN_CAPTURE=1 go test -tags chdb -run TestCaptureGolden -v ./goldenreplay/...`
from `go/`. On a Mac with no Linux libchdb, use `Dockerfile.capture`. It is a local-only,
native-arm64 image (works under colima) that is ready to `docker run` `TestCaptureGolden`
with `go/testdata` bind-mounted, so the new archive lands on the host. See its header comment. After it, `TestGoldenCorpus` must pass, and the diff of `golden.tar.gz` entries must
touch **only** the routes above. Report any other changed route in the PR description and
explain it, or revert it.

## Tests

- Unit (FakeDB/no chDB): update the existing SQL-text assertions
  (`cov95_b16_chart_builder_sql_test.go:94,114-120`, `coverage_pure_c_test.go:615-649`,
  `cov95_b13_chart_spec_test.go:377-383`) to the new SQL. Add one assertion that the
  `otel_traces` SQL contains no `TimestampTime`.
- **Execution test (new, `//go:build chdb`)** in `go/cmd/sobs`: open a temp store (pattern:
  `go/internal/store/insert_roundtrip_test.go`), apply the embedded schema (`schema.go`), then
  for every template in `chart_spec.go:34` × every builder source in `compileBuilderSQL`'s
  `supported` map, compile and `Execute` the SQL on the empty schema. Assert there is no error.
  Unit tests that only check SQL text missed X3. This test catches that whole class of bug.
  **Wire it into CI.** `Dockerfile.ci` runs plain `go test ./...` and runs `-tags chdb` only
  for `./goldenreplay/...` (`Dockerfile.ci:85-86`). Without a CI change, a chdb-tagged test in
  `cmd/sobs` never runs. Append
  `&& go test -tags chdb -count=1 -run TestBuilderSQLExecutes ./cmd/sobs/` to that `RUN`
  chain, or use whatever name you give the test. Specs 01–04 extend the same test with
  their evaluator/explorer SQL.
- Coverage floor (`go/COVERAGE_FLOOR`, 85.0 %) must still pass.

## Acceptance

1. A builder chart with `source_view: otel_traces` returns rows on a store with spans in the
   window (manual check, or the chdb test with one inserted span).
2. `time_series_percentiles` on any source returns `p95 ≤ p99`, both inside the series'
   trailing-window min/max.
3. `/traces/help` no longer claims attribute matching.
4. Golden corpus passes after one re-capture that touches only the routes listed above.
