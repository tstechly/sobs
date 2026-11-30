# Prompt 04 — Metrics catalog and metrics explorer

Three PRs, one prompt each. Copy the **Common** block plus **exactly one** PR block below the
line into a fresh coding-agent session at the repo root. Order: PR 1 and PR 2 any time; PR 3 only
after spec 02 PR B is merged. Links from captured pages into the new pages are **not** part of
any of these; they go into the single batched re-capture PR described in spec 03 §9.

---

## Common (copy with every PR block)

You are implementing part of `docs/observability-specs/specs/04_metrics_explorer_and_catalog.md` in the
SOBS repo (Go server in `go/cmd/sobs`, embedded chDB, Jinja-subset templates in repo-root
`templates/`). Read the spec first. It is the source of truth. This prompt adds only how to work.

**Hard constraints (read before editing):**
- **Golden corpus.** `go/goldenreplay` byte-diffs every captured route against
  `go/testdata/golden.tar.gz`. This work must not change any captured byte:
  - Don't edit any existing file under `templates/` (`base.html` included). Check with
    `git diff --stat main -- templates/`: only your new templates may appear.
  - Don't change existing routes, handlers, SQL strings, views or `schema.sql`.
  - Don't add the new pages to `aiActionPageTemplates` (`ai_helper_context.go`): the AI action
    manifest is captured.
  - The Metrics nav item is highlighted without editing `base.html`: the routes live under
    `/metrics/` (client-side prefix match) and the handlers pass endpoint `"view_metrics"` to
    `renderPageReq` (base.html's server-side highlight already lists it). Comment this in code.
- **No DDL.** `ensureSchema` never upgrades existing stores. Read existing tables only.
- **`url_for`.** Don't edit `urlmap_gen.go` (its generator input is gone). Add entries in
  `go/cmd/sobs/urlmap_native.go`'s `init()`; create the file if spec 03 hasn't.
- **Method guard.** New paths aren't in `rawRouteAllow`; handlers return 405 with
  `Allow: GET, HEAD` for other methods.
- **SQL.** `?` params for every user value, including attribute keys (`Attributes[?]`) and the
  group-by key. The only spliced tokens are function names from Go allowlists and fixed table
  names. No alias may equal a column name of the table read. Wrap `UNION ALL` before
  `ORDER BY`/`LIMIT`. Iterate attribute filters in sorted key order. Filter and bucket on
  `TimeUnixMs` (partition key). The spec's SQL is **unexecuted**; the chdb test decides.
- **Window helpers.** Reuse `pageWindow`/`seriesBounds`/`bucketAxis` from
  `go/cmd/sobs/page_window.go` if it exists (`grep -rn "func pageWindow" go/cmd/sobs`).
  Otherwise create that file with spec 03 §3.5's exact signatures. Cap window **length** at 7
  days; never reject old windows. Empty buckets are **gaps** (null), never zero.
- **Templates.** Only constructs already in `templates/traces.html` or
  `templates/metrics_anomaly.html`. ECharts via `static/echarts.min.js` and `| tojson`, as
  `metrics_anomaly.html` does. No new JS files, CSS frameworks or Go modules.
- **Coverage floor** `go/COVERAGE_FLOOR` (85.0 %): unit + FakeDB tests alone must cover the new
  code. The chdb test is extra and needs its own `Dockerfile.ci` line (CI runs chdb tests only
  for `./goldenreplay/...` otherwise).
- Locate code by **function name**: `handleViewMetricsAnomaly`, `renderPageReq`,
  `timeWindowConditions`, `normalizeChTimestampTime`, `publicDashboardQueryError`, `route`
  (`route_guard.go`), `addChart`, `compileChartSpec`, `defaultChartSpec`, `validateChartQuery`,
  `sqlLiteral`, `counterRateSQL`.

**Verification (every PR), from `go/`:**
- `gofmt -l ./cmd/sobs` (no output), `go vet ./... && go test ./...`
- with libchdb: `CHDB_LIB_PATH=… go test -tags chdb -run MetricsExplorer ./cmd/sobs/`
- replay, which must pass **without** re-capture:
  `CHDB_LIB_PATH=… go test -tags chdb -run TestGoldenCorpus ./goldenreplay/...`
- the coverage gate as in `CONTRIBUTING.md` "Coverage floor".

**No local libchdb?** (Linux `.so`; see `go/CHDB_PIN.md`.) Do everything else and plain
`go test`, then run the chdb test and replay in the local-only `Dockerfile.capture` image or in
CI. If you can't, say so in the PR description and leave the PR as draft.

**PR description lists:** new files, replay result (no re-capture), test commands with results,
which spec-03 helpers were reused or created, and screenshots (light, dark, narrow viewport).

---

## PR 1 — `/metrics/catalog`

**Goal:** spec §4. One page listing every (metric, kind) with points in the window: kind
(gauge/counter/updown/histogram), unit, description, data-point series count, services, points,
last seen; filters `q`, `service`, `kind`; window picker; links to the explorer (even before
PR 2 exists, the link target is just `/metrics/explorer?metric=…&kind=…`) and to
`/metrics/anomaly?metric=…`.

**Steps:**
1. Read spec §2 and §4, `handleViewMetricsAnomaly` and `templates/metrics_anomaly.html`.
2. TDD the pure parts: window parsing (reuse/move), filter-arg builder (args repeated once per
   union branch from **one** helper), kind label mapping, limit notice.
3. One builder func for the catalog query returning `(sql, args)`. Keep it off the
   `Attributes` map (spec §4 explains why).
4. `handleViewMetricsCatalog`, route line next to `s.route("/metrics/anomaly", …)`,
   `urlmap_native.go` entry `view_metrics_catalog`, `templates/metrics_catalog.html`.
5. FakeDB handler tests rendering the real template with non-empty rows, empty, filtered,
   limit hit, query error → `error_msg`, POST → 405.
6. chdb test `TestMetricsExplorerCatalog` in `go/cmd/sobs/metrics_explorer_chdb_test.go`: open a
   temp store like `go/internal/store/insert_roundtrip_test.go`, apply `schemaSQL` via
   `splitSQLStatements`, insert gauge/sum/histogram rows, and assert ordering **across** the
   union and the counts. Add the `Dockerfile.ci` line.

**Done when:** spec §11 PR 1 criteria hold.

---

## PR 2 — `/metrics/explorer` (gauges, up/down sums, export)

**Goal:** spec §5. Picker state; per-metric header from the info query (unit, description,
exact series count, attribute keys, kind chooser); one chart with time rollup per series then
space aggregation per group; `service` and repeated `attr=key:value` scope; one `group_by`;
top 20 groups with a "N hidden" notice; legend table; export of single-series charts to a
dashboard through the existing `add_chart` form. Counters (`IsMonotonic = 1`) show raw values
with the spec §3 notice until PR 3.

**Steps:**
1. Read spec §2, §3, §5, and `addChart`, `compileChartSpec`, `defaultChartSpec("custom_echarts")`,
   `validateChartQuery` and `queryDenyRe` in `chart_spec.go`.
2. TDD the pure parts: `parseAttrFilters` (first-colon split, missing colon, sorted), allowlist
   fallbacks for `rollup`/`space`/`kind`, top-20 ranking with ties, null-filling bucket axis,
   legend stats, `inlineArgs` (quotes, `?` inside a quoted literal, deny-word → `unhex`).
3. Builders: picker (`otel_metrics_1m_agg`), info query, series query (spec §5.3) with a
   `RelativeS` mode for export. One builder serves both the page and the export SQL; don't
   hand-write a second query.
4. Export: build `chart_spec_json` from `defaultChartSpec("custom_echarts")` with
   `override_sql = SELECT toDateTime(bucket_s) AS time, value FROM (…) ORDER BY time`. Run it
   through `compileChartSpec` in the handler; disable the button with the message if it fails.
   Test: the generated spec compiles for a metric containing `'`, a scope value `DELETE`, a
   service `delete-worker`, and selects `time, value` in that order. Form posts with
   `hx-boost="false"`; action set from the selected dashboard.
5. `handleViewMetricsExplorer`, route, `urlmap_native.go` entry `view_metrics_explorer`,
   `templates/metrics_explorer.html`.
6. FakeDB handler tests: picker, single series, grouped, kind chooser, unknown params, error,
   POST → 405, user values only in args.
7. Extend the chdb test with spec §8's gauge vectors (two pods: avg 2, sum 4, max 3; group by
   `k8s.pod.name` → 2 groups), the info query, and the floored-window check.
8. Manual check: send gauges for two pods (OTLP/JSON curl to `/v1/metrics` with different
   `k8s.pod.name` data-point attributes), explore with each `space`, group by the pod, export to
   a new dashboard, open the dashboard and see the chart render.

**Done when:** spec §11 PR 2 criteria hold.

---

## PR 3 — counters and histograms (only after spec 02 PR B is merged)

**Precondition check:** `grep -n "func counterRateSQL" go/cmd/sobs/metrics_query.go` exists and
`ingestOTLPMetrics` merges resource attributes into `Attributes`. If not, stop and report: the
results would be wrong for multi-pod services (spec §0).

**Goal:** spec §3 rows for counters and histograms, §6. Counter rate via `counterRateSQL` (add
`RelativeS` for export); interleaving notice; histogram p50/p75/p90/p95/p99, avg, count rate
from one SQL snapshot per series per bucket, with deltas, merge and quantile in Go.

**Steps:**
1. Read spec §6 and spec 02 §B5/§B6.
2. TDD `go/cmd/sobs/metrics_hist.go`: `histDelta`, `histMerge`, `histQuantile` against spec
   §6.3 vectors 1–7 **exactly** (use a small epsilon for the repeating decimals). Write the
   tests first.
3. Histogram builder (spec §6.2) and the Go pipeline: cumulative deltas per series with reset
   handling, delta-temporality merge, per-group merge, quantile/avg/count rate, row-cap notice.
4. Counter path: call `counterRateSQL(rateQuery{…})`; add the `RelativeS` field there (update
   its unit test) and make export work for counter rates.
5. FakeDB tests for both kinds; chdb vectors from spec §8 (spec 02's counter vectors through the
   explorer path; cumulative histogram `[0,0,0]` → `[5,4,1]` → p50 10, p95 100; delta histogram
   with two rows in one bucket).
6. Manual check: run an app with an OTel SDK HTTP server instrumentation (it emits a duration
   histogram and request counters) behind the shipped collector; compare explorer p95 with the
   service page p95 from spec 03 (they measure different things, so expect similar, not equal).

**Done when:** spec §11 PR 3 criteria hold.
