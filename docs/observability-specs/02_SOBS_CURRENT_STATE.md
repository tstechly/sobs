# 02 — SOBS current state (logs, traces, metrics)

Snapshot of `main` @ `2e5cb77c` (2026-11-29). Every claim cites code. Paths are relative to the
repo root; `sobs/` = `go/cmd/sobs/`.

## 0. Constraints that shape any change

- **Golden corpus.** `go/goldenreplay` boots the binary and **byte-diffs every existing route**
  against `go/testdata/golden.tar.gz` (CONTRIBUTING.md:36-47). Changing the HTML/JSON of an
  existing route (e.g. `/logs`, `/traces`, `/metrics`) requires an intentional re-capture with
  `SOBS_GOLDEN_CAPTURE=1 go test -tags chdb -run TestCaptureGolden ./goldenreplay/...`
  (`go/goldenreplay/capture_test.go` header) and a native `libchdb` (`go/CHDB_PIN.md`).
  **New routes are not in the corpus** → additive designs are cheaper, with two traps:
  - **Left nav lives in `templates/base.html`** (12 `url_for('view_…')` links). Adding a nav
    entry for a new page changes *every* captured HTML route → full re-capture. Option: ship new
    pages without a nav link first (link from existing page in the same re-capture later), or
    accept one re-capture per batch of nav changes.
    **Zero-re-capture option (used by spec 03):** put the page under an existing nav item's
    path (e.g. `/traces/services`). base.html's client-side `syncActiveNavLinks`
    (`templates/base.html:1180-1196`) prefix-matches `link path + '/'`, and the handler can pass
    the parent's endpoint (`"view_traces"`) to `renderPage*`, since `baseContext` uses it only
    for `request.endpoint` (`sobs/render.go:182-199`).
  - **`url_for` for new endpoints.** `sobs/urlmap_gen.go` says "generated, DO NOT EDIT", but its
    input (`migration/manifest/routes.generated.json`) isn't in the repo and no page has been
    added since the Go cutover. Register new endpoints in a hand-written `init()`
    (`urlmap_native.go`, spec 03). New exact paths aren't in `rawRouteAllow`
    (`sobs/route_allow_gen.go`), so `route()` leaves them unguarded and the handler must reject
    other methods itself.
  - **AI action page map.** `aiActionPageTemplates` (`sobs/ai_helper_context.go:133`) feeds
    `actionMetaForID` (scanned in sorted page order, `sobs/ai_action_execute.go:87`) and the
    captured `/api/ai/helper/actions/manifest`. Leave new pages out of it until a re-capture PR.
  - **Dashboard export path.** A chart can be added with no new endpoint: POST
    `/dashboards/<id>/charts` (`addChart`, `sobs/handlers_forms.go:1159`) with `title` +
    `chart_spec_json` (raw-SQL `custom_echarts`, `defaultChartSpec`). Stored chart SQL is literal
    text (no params, relative `now() - INTERVAL` windows), and `validateChartQuery`'s
    `queryDenyRe` (`sobs/chart_spec.go:39`) scans literals too, so values like `DELETE` or
    `delete-worker` are rejected unless encoded (spec 04 §5.4 uses `unhex`).
  - **Schema introspection routes are captured** (`get__api_query_schema`,
    `get__api_table_explorer_tables` in `go/testdata/manifest.json`). They expose only the
    allowlist `queryAllowedTablesBuiltin` (`sobs/handlers_pages.go:628-635`), so **new tables /
    views are invisible to the corpus unless allowlisted**, but **new columns on allowlisted
    tables** (e.g. `otel_metrics_*`, `otel_traces`) change those captured responses.
  - **Opt-in params and static files are free.** A new query parameter on a captured API (spec
    08's `detail=1` on `/api/traces/span/<id>`) changes nothing if captured cases don't send it
    and the default path keeps its SQL text. `url_for('static', …)` is plain
    `/static/<filename>` with no content hash (`urlmap_gen.go:186`), and only `sobs-ansi.js` and
    `rum.*` are captured, so a new static JS file is free; only the `<script src>` line in a
    captured template costs a re-capture. `traces.html`'s scripts block is outside
    `{% if trace_detail %}`, so any JS edit there changes all 11 `get__traces*` cases.
  - **Output masking types.** `maskPayloadJSON` (`sobs/output_mask.go:134`) descends only into
    `*jsonenc.Object` and `[]any`; `redactScalar` turns Go maps, typed slices and `chDateTime`
    into the mask string. New masked payloads must use ordered objects, `[]any` and string
    timestamps, and derive values (summaries, formatted SQL) only after masking.
- **No schema migration path.** `ensureSchema` (`sobs/schema.go:16-31`) runs `schema.sql` only
  when `otel_logs` is missing. Existing stores and the golden fixture (a pre-built chDB dir,
  `go/testdata/fixtures/base.tar.gz`) never see new DDL. Prefer zero-DDL designs. Otherwise add an
  idempotent, parity-skipped upgrade step (gap X5). `/api/query/schema` reads live
  `system.columns` (`sobs/query_introspect.go:66-83`), so editing `schema.sql` alone doesn't
  change captured bytes.
- **Zero-DDL config store.** New feature config can live in a `sobs_app_settings` key
  (`schema.sql:742`; `appSetting` `sobs/dbutil.go:258`, `setAppSetting`
  `sobs/handlers_forms.go:31`). No fixture holds a key a new feature introduces, so a feature
  whose empty config is a no-op is golden-neutral. Spec 09 stores `logs.config` there and
  caches the compiled form in memory (tag rules, by contrast, re-read `sobs_tag_rules` on every
  ingest batch, `loadTagRulesCtx`).
- **Coverage floor 85.0 %** combined unit + replay (`go/COVERAGE_FLOOR`, CONTRIBUTING.md:49-61).
  New code needs tests in the same PR.
- **Parity-mirrored quirks.** Many behaviours deliberately mirror the retired Python app
  (comments say "mirrors app.py …"). Fixing one changes captured output → needs re-capture.
- **Single process, embedded chDB**, ~1 GB RAM target (README "System Requirements"). All DB
  access is serialized; heavy per-request aggregation over raw tables competes with ingest.
- **Lean dependency stance.** `go/go.mod:15` notes a past dependency choice was made so that
  "no grpc, no otlp module" got pulled in; treat adding gRPC as a deliberate decision.

## 1. Ingestion

| Capability | Evidence | Notes |
|---|---|---|
| OTLP/HTTP `/v1/logs`, `/v1/traces`, `/v1/metrics` (JSON + protobuf, gzip) | `sobs/handlers_v1_ingest.go`, `sobs/otlp_ingest.go:460` (`ingestOTLPMetrics`), `sobs/otlp_proto.go`, `sobs/otlp_decompress.go` | HTTP only. |
| OTLP/gRPC | **absent** — `go/go.mod:15` "no grpc"; `Dockerfile.go:65,71` binds HTTP on **4317** | Port 4317 is the conventional *gRPC* port; SDKs defaulting to gRPC fail. |
| Metric types: gauge, sum, histogram | `sobs/otlp_ingest.go:490-520` | sum keeps `IsMonotonic` + `AggregationTemporality`. |
| Exponential histogram, summary | `sobs/otlp_ingest.go:521-530` | **Silently replaced by a gauge row with Value=0, empty attributes, timestamp=now()** (parity with retired app.py). Counted as accepted. Data corruption, not a drop. |
| Metric resource attributes | `sobs/otlp_ingest.go:465-487` (resource attrs read only for `service.name`; row built from data-point attrs); `sobs/schema.sql:134-186` (no ResourceAttributes column) | `host.name`, `k8s.pod.name`, `service.version`, `deployment.environment` on the *resource* are lost for metrics. |
| Exemplars | not stored (no column in `sobs/schema.sql:134-186`) | No metric→trace jump. |
| Ingest-time tag rules (match on service/severity/body/attrs/span name → tag) | `sobs/ingest_tag_rules.go:26-156`, table `sobs_tag_rules` `sobs/schema.sql:602` | Tags stored in side table `sobs_record_tags` (`schema.sql:619`). Labels only — no parsing, no attribute rewrite, no drop. |
| Log attribute key catalog | `sobs_log_attr_keys` `sobs/schema.sql:631`, `sobs/ingest_attr_keys.go` | Feeds field hints/autocomplete. Despite the name it is keyed by `RecordType`, and OTLP trace ingest also records `span` and `resource` keys (`otlp_ingest.go:416-417`; logs add `resource` at `:275`), capped by `SOBS_LOG_ATTR_KEYS_MAX` (default 20000). Only the `log` keys reach the UI today (`handlers_misc.go:368`; the other read, `ingest_attr_keys.go:44`, only primes the ingest dedup cache). Spec 05 uses the span keys for explorer autocomplete. |
| PII/secret masking | README "Privacy controls"; `templates/settings_masking.html` | Output-side masking. |
| Non-OTLP: RUM, errors, AI, apps/releases | `sobs/server.go:257-263` | SOBS-specific endpoints. |
| Prometheus / StatsD / syslog / vendor agents | **absent** natively; README "Prometheus / OTEL metrics" uses an OTel Collector sidecar bridge | Acceptable — collector is the standard bridge. |

## 2. Storage

| Table / view | Evidence | Notes |
|---|---|---|
| `otel_logs` | `sobs/schema.sql:1-22` | Body, Severity, ServiceName, Resource/Scope/Log attribute Maps, TraceId/SpanId. ORDER BY (ServiceName, TimestampTime, Timestamp). |
| `otel_traces` | `sobs/schema.sql:24-54` | Span-level rows, Events + Links nested, Duration ns. ORDER BY (ServiceName, SpanName, toDateTime(Timestamp)). **No `TimestampTime` column** (unlike `otel_logs`). |
| `otel_metrics_gauge/sum/histogram` | `sobs/schema.sql:134-186` | Per-data-point; Attributes Map + AttrFingerprint. Histogram stores BucketCounts + ExplicitBounds. |
| `otel_metrics_1m_agg` + MVs → `v_otel_metrics_1m` | `sobs/schema.sql:190-255` | 1-minute rollup stores **avg(Value)** for gauge **and sum**, and **avg(Sum/Count)** for histograms. No rate/delta for cumulative counters, no min/max/last, no bucket merge → **no percentiles from histograms**. |
| `v_otel_metrics_anomaly` | `sobs/schema.sql:257-352` | Rolling 60-row mean ± stddev over `v_otel_metrics_1m`. |
| `v_derived_signals_1m` | `sobs/schema.sql:354-510` | Fixed per-service 1-min signals: logs `log_volume`, `error_volume`, `error_ratio`; traces `trace_volume`, `trace_error_ratio`, `latency_p95_ms`; errors `exception_volume`; RUM vitals. Computed on read from raw tables (view, not MV). |
| `v_derived_signals_anomaly` | `sobs/schema.sql:511` | Same scoring as metrics anomaly. |
| Pinned high-fidelity metric copies | `sobs/schema.sql:881-958` (`sobs_raw_windows`, `*_pinned`) | Raw-window retention design (`docs/KUBERNETES_METRICS_RETENTION_WINDOW_DESIGN.md`). |
| Retention | `sobs/handlers_datamgmt.go:28-60` (`ALTER TABLE … MODIFY TTL`) | Per-table day TTL from Data Management settings; S3 backup/restore. |

## 3. Logs (`/logs`, `sobs/handlers_pages.go:2363`, `templates/logs.html`)

| Capability | Evidence | Notes |
|---|---|---|
| Filters: service (multi), level (multi), body regex (include/exclude), trace ID(s), time range, limit, sort | `templates/logs_help.html`; `templates/logs.html:99-125,190` | |
| SQL WHERE filter + `has_tag()` helper + validation + field autocomplete | `templates/logs.html:136-147`; routes `/api/logs/validate-filter`, `/api/logs/field-hints` | Power-user path; no `key:value` query language. **`has_tag()` never matches** (gap L15): it compares raw `MD5()` bytes with the hex `RecordId` (`handlers_pages_logs_errors.go:262`); captured `get__logs__logsview_sql_hastag` shows "No logs found" for a seeded tag. |
| Time filtering and partition pruning | `otel_logs` is `PARTITION BY toDate(TimestampTime)`, `ORDER BY (ServiceName, TimestampTime, Timestamp)` (`schema.sql:20-21`); `/logs` filters on `Timestamp` only (`timeWindowConditions`, `query_filters.go:182`) and has **no default window** | A `Timestamp` bound can't prune `TimestampTime` partitions. Spec 06 §4.0 adds whole-second `TimestampTime` bounds on new pages. No writer sets `TimestampTime`; the column default fills it. |
| Severity | OTLP upper-cases `severityText` and defaults to `INFO` (`otlp_ingest.go:246`); every writer sets `SeverityNumber` from `severityNumber()` (`ai_emit.go:13`: 1/5/9/13/17/21, unknown text = 9) or writes 9/17 directly | `SeverityNumber` buckets are the closed status set (spec 06 §2.2). The OTLP `severityNumber` field is never read, so a number-only record is stored as INFO (gap L17, spec 09 PR 1). |
| Resource attributes on log rows | OTLP log rows: in `ResourceAttributes` **and** merged into `LogAttributes`; OTLP span-error rows: only in `LogAttributes` (`ResourceAttributes = {}`, `otlp_ingest.go:392,402`); `/v1/errors` and RUM rows: none | Query resource keys on logs via `LogAttributes`. |
| Query Statistics panel: counts by level, by service, by tag (click to filter) | `templates/logs.html:161-260` | No counts for arbitrary `LogAttributes`/`ResourceAttributes` keys → **no general facets**. |
| Manual "advanced analysis": top message patterns, error families, keywords, hints | `templates/logs.html:262-321`; `computeAdvancedLogAnalysis` (`handlers_pages_logs_errors.go:393`) | Patterns are display-only: no "filter to this pattern", no pattern counts over time. The analysis loads **every** matching row into Go (no `LIMIT`, `handlers_pages.go:2520`), gap L16. |
| Live mode (in-page streaming, pause-on-scroll) + SSE `/tail` | `templates/logs.html:37-64`; `sobs/handlers_tail.go:70` | |
| Saved reports (filter presets), import/export/share | README "Saved reports", `/api/reports*` routes | Covers saved views. |
| ANSI colour rendering | `templates/logs.html:62` | |
| Log volume histogram / timeseries on the page | **absent** (no chart element in `templates/logs.html` ids list) | |
| Group-by-attribute analytics (top list / table / timeseries split by attribute) | **absent** | Only via NL→SQL Query page (`/query`) or dashboards with raw SQL. |
| Surrounding-context view ("show logs around this line") | **absent** (no match for context/surrounding in `templates/logs.html`) | |
| Parsing pipelines (grok/regex extract, JSON-in-body parse, remappers) | **absent** — tag rules only label records (`sobs/ingest_tag_rules.go`) | Spec 09 PR 3. Tag-rule `regex` conditions use regexp2 (backtracking) compiled per row (`compileUserRegex`), so they are not a model for ingest-time parsing. |
| Logs→metrics (custom, user-defined) | **absent**; fixed derived signals only (`schema.sql:354-388`) | Spec 09 PR 5. The 1 m metric rollup MVs store `avgState(Value)` (`schema.sql:203-243`), so ingest-generated delta rows must be one per series per minute. |
| Ingest exclusion / sampling filters | **absent** | Everything received is stored until TTL. Spec 09 PR 4. |

## 4. Traces (`/traces`, `sobs/handlers_pages.go:2828-2948`, `templates/traces.html`)

| Capability | Evidence | Notes |
|---|---|---|
| Span list (not trace list): ts, trace/span id, name, service, duration, status, http method/url/status | `sobs/handlers_pages.go:2884-2905` | One row per span; no root-span / trace-level grouping. |
| Filters: service (multi), trace ID, time range, regex | `sobs/handlers_pages.go:2857-2868` | **Regex applies to `SpanName` only** (`:2867`) although `templates/traces_help.html` says "span name and attributes" — doc/code mismatch. No filter on duration, status, span kind, HTTP status, or any attribute. |
| Trace detail: waterfall (span tree by parent id, status-coloured bars, expandable attributes), timeline overlays, related logs/errors, work-item links, pagination for huge traces | `sobs/handlers_pages_traces_detail.go:33-148,378`; `templates/traces_help.html` | Lazy raw-span accordion (README beta.1). |
| Incident evidence view (errors, logs, spans, RUM, anomaly state around a trace/error) | `sobs/handlers_pages.go:1782` (`/incident`) | Strong SOBS differentiator. |
| Service list / service page with RED (rate, error %, p50/p95/p99) | **absent** — no `/services` route (route list in `sobs/server.go`); Summary page only lists service names + counts (`sobs/handlers_pages.go:3282-3293`) | Only `latency_p95_ms` + `trace_error_ratio` per service via derived signals on `/metrics`. |
| Endpoint/resource table per service (SpanName / `http.route`) | **absent** | |
| Latency distribution histogram | **absent** | |
| Service map / dependency graph | **absent** (no route, no query joining parent/child spans across services) | |
| Flame graph, span-list summary (% exec time per service), in-trace search | **absent** (waterfall only) | `computeActiveTimelineMs` exists (`handlers_pages_traces_detail.go:177`). Spec 08 adds them on a new `/traces/view` page instead of editing the captured waterfall, reusing the pure `buildSpanTree` (`:33`); its Q1 reads `toUnixTimestamp64Nano(Timestamp)` because `tsStrToEpochMs` truncates to µs. |
| Version / environment breakdown (`service.version`, `deployment.environment`) | **absent** in UI; attributes only referenced in `sobs/onboarding_issues.go`, `sobs/telemetry.go` (self-telemetry uses the old `deployment.environment` key) | Spec 10. Where the tags live per signal: spec 10 §2. `/v1/errors` stores env/version only if the client puts them in `attributes`; RUM rows carry none. A release registry exists (`sobs_apps`, `sobs_app_releases` with `ReleaseVersion`, `Environment`, `ReleasedAt`, `schema.sql:790-821`) but nothing maps an app to a `ServiceName`. `cve_scan.go:434-440` uses the app name (else slug) as the service, so spec 10 §5.5 adopts `Slug = ServiceName OR Name = ServiceName` |
| Span events (exceptions) / links / kind | The columns exist (`schema.sql:40-50`), **but OTLP ingest never fills `Events`/`Links`**. `SpanKind` comes from a `span.kind` attribute (default `INTERNAL`), not the OTLP `kind` field. `StatusMessage` comes from a `status.message` attribute. Scope name/version are empty (`ingestOTLPTraces`, `otlp_ingest.go:300-360`) | Corrected in iteration 2; iteration 1 wrongly said events were stored. Gap T18. Consequence: `SpanKind = 'SERVER'` can't identify entry spans today, so use `ParentSpanId = ''` as the fallback. |

## 5. Metrics

| Capability | Evidence | Notes |
|---|---|---|
| `/metrics` page = **derived signals** list with anomaly state, filters service/regex/attr fingerprint/hours | `sobs/handlers_pages.go:2664-2806` (queries `v_derived_signals_anomaly`) | Not a metrics explorer. |
| `/metrics/anomaly` = single raw OTel metric drilldown | `sobs/handlers_pages.go:2193-2310` (`?metric=` → `v_otel_metrics_anomaly`, else derived signals; LIMIT 500) | Per (service, metric, attr fingerprint) 1-min avg + baseline band. Needs the metric name up front; no metric picker list, attribute key/value filter, group-by, or aggregation choice. Closest thing to a metrics explorer, but its 7 captured cases make extending it a re-capture, so spec 04 adds a sibling `/metrics/explorer` instead and only links to it later. |
| Metric retention | `sobs/metrics_retention.go:78-99` (raw tables TTL `SOBS_RAW_METRICS_TTL_HOURS`, default 48 h; `*_pinned` 14 d; ALTERs skipped under parity); `otel_metrics_1m_agg` has **no TTL** (`schema.sql:190-200`) | Raw points (needed for per-instance rates, group-by on attributes, histogram buckets) exist for 48 h; beyond that only the per-fingerprint 1-min average survives, forever. `ttl_only_drop_parts = 1` means rows can outlive the TTL until a whole daily part expires. |
| Anomaly rules (threshold / seasonal, primary + secondary signal) + auto-generate + auto-dashboard | `sobs_anomaly_rules` `schema.sql:110-132`; `/metrics/rules*` routes | |
| Dashboards + chart builder (templates: overlay, anomaly, dual axis, heatmap, box plot, gauge KPI) + raw SQL mode | `sobs/chart_builder_sql.go:42-230`; `/api/dashboards/*` | Builder filters by service + metric name + attr **fingerprint** only — no attribute key/value filter, no group-by attribute, no space aggregation choice, always `avg` per minute. |
| Chart builder `time_series_percentiles` | `sobs/chart_builder_sql.go:211-214` | **Mislabelled:** "p95" = `baseline_upper` (mean + 3σ), "p99" = `greatest(baseline_upper, value)`. Not percentiles. |
| Chart builder source `otel_traces` | `sobs/chart_builder_sql.go:178-184` | Filters on `TimestampTime`, which **does not exist** on `otel_traces` (`schema.sql:24-54`) → likely query error (static read; not executed). |
| NL→SQL Query page + Table Explorer | `/query`, `/table-explorer`; `sobs/query_exec.go:466` | Escape hatch for anything ad hoc (read-only SQL guardrails). |
| Kubernetes page | `sobs/handlers_pages.go:4013` | Cluster status from metrics. |
| Metrics explorer (pick metric, filter by attribute, group by attribute, sum/avg/min/max, rollup interval, rate for counters) | **absent** | |
| Metrics catalog (name, type, unit, description, series count, attribute keys, last seen) | **absent** as a page (data is in tables) | |
| Histogram percentiles (p50/p95/p99 from buckets) | **absent** — `BucketCounts`/`ExplicitBounds` are read only by the pinned-window copy (`sobs/background_tasks.go:123`) and DDL | Buckets are stored, so computable. |
| Counter rate/delta (cumulative → per-second) | **absent** — `IsMonotonic` read only by pinned copy (`sobs/background_tasks.go:127`); no `runningDifference`/`lagInFrame` anywhere; rollup averages raw cumulative values (`schema.sql:217-228`) | Charts of monotonic cumulative sums show ever-growing lines. |
| Arithmetic between metrics, timeshift compare | **absent** outside raw SQL | |

## 6. Alerting / notifications

| Capability | Evidence | Notes |
|---|---|---|
| Notification channels: Slack, webhook, email, browser push | `sobs_notification_channels` `schema.sql:678`; `sobs/notify_dispatch.go` | |
| Notification rules: any/all of conditions, severity, cooldown | `sobs_notification_rules` `schema.sql:711-725` | |
| Condition type `signal`: avg of a **derived signal** over 1–60 min window vs threshold | `sobs/notif_check.go:200-225` | Only the fixed signals in §2 — **no raw OTel metric, no log query, no per-endpoint latency**. |
| Condition type `tag`: count of tagged records in window | `sobs/notif_check.go:228-265` | Closest thing to a log monitor (needs a tag rule first). |
| **Evaluation scheduler** | **absent.** Rules run only when something calls `POST /api/notifications/check` (`sobs/notif_check.go:473`; UI text `templates/settings_notifications.html:197,734`: "call this endpoint periodically with a scheduler or cron job"). `startBackgroundWorkers` starts only raw-window copy, CVE scan, GitHub health (`sobs/background_tasks.go:26-33`). Shipped callers are manual: `examples/notifications/webhook_example.py:131` (curl), `scripts/validate_agent_rule_issue_flows.py:330` (test script). No CronJob in `k8s/`, none in `docker-compose*.yml`. | A stock install never fires an alert (also gates automatic agent runs). |
| Alert state (OK→ALERT→OK), recovery notifications, per-group multi-alert, mute/downtime, history UI | **absent**: only `LastFiredAt` + cooldown (`schema.sql:720`); `sobs_notification_log` records sends (`schema.sql:727`) | |
| Agent rules (auto GitHub issue creation) | `sobs_agent_rules` `schema.sql:662` | SOBS-specific. |

## 7. Correlation

| Capability | Evidence |
|---|---|
| Log ↔ trace via TraceId/SpanId on logs; trace detail shows related logs/errors; logs filter by trace ID | `schema.sql:4-5`; `templates/traces_help.html`; `templates/logs_help.html` |
| Incident view aggregates errors/logs/spans/RUM/anomaly around a trace or error | `sobs/handlers_pages.go:1782` |
| RUM ↔ trace | RUM sessions table shares TraceId column (`schema.sql:56-77`) |
| Trace ↔ metrics context: trace detail overlays metric windows/signals around the trace time | `sobs/handlers_pages.go:2911-2927` ("timeline/window/metric overlays"), `sobs/handlers_pages_traces_detail.go:282`, view `v_otel_metrics_signal_context` (`schema.sql:1021`) — reuse for infra-correlation work |
| Metric ↔ trace (exemplars) | absent |
| Environment / version service tagging across pages | absent (spec 10). Trap: the captured `/api/setup-wizard/steps` cases already send an `env` query param with another meaning, so env scoping must stay per handler, never global (`baseContext`, `base.html`) |

## 8. Verification method for "absent" rows

Each ❌ above was checked by targeted search, not inferred: route list in `sobs/server.go`;
`grep -iE 'flame ?graph|service ?map|dependency (graph|map)|apdex'` over `templates/ static/
go/cmd/sobs` (no hits); `toStartOf*` bucketing over `otel_logs` only in `chart_builder_sql.go`;
`service.version|deployment.environment` only in `onboarding_issues.go`, `telemetry.go`;
`grok|extract rule|drop rule|sample rate` only in self-telemetry (`telemetry.go:81`); periodic
loops only in `background_tasks.go:26-33`, `enrichment_loops.go`, `handlers_tail.go`,
`telemetry.go`; `BucketCounts|ExplicitBounds|IsMonotonic|runningDifference|lagInFrame` read
only by ingest, DDL and the pinned-window copy; `context` absent from `templates/logs.html`;
`TimestampTime` used on `otel_traces` only at `chart_builder_sql.go:183`.

**Inferred from reading the handler, not from a repo-wide search:** metrics catalog,
arithmetic/timeshift functions, log group-by analytics (handlers `handleViewMetrics`,
`handleViewMetricsAnomaly`, `handleViewLogs` contain no such query; `/query` raw SQL can do all
of them ad hoc). Not executed at runtime: the X3 chart-builder bug (static read; unit tests only
assert SQL text, `cov95_b16_chart_builder_sql_test.go:114-120`).
