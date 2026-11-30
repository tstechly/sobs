# 03 — Gap matrix: requirements vs SOBS today

Inputs: [01_REQUIREMENTS.md](01_REQUIREMENTS.md) (requirements, `[must]` items only unless
noted) and [02_SOBS_CURRENT_STATE.md](02_SOBS_CURRENT_STATE.md) (SOBS, with code evidence).

**Status**: ✅ has it · 🟡 partial · ❌ missing · 🐞 present but wrong · ⛔ N/A by design.
**Effort**: S ≈ one focused agent session · M ≈ 2–4 sessions · L ≈ multi-PR.
**Touch**: `add` = new routes / non-allowlisted tables / views only → golden corpus untouched
*provided* no left-nav link is added (`templates/base.html` is in every captured page) and no
column is added to an allowlisted table · `mod` = changes an existing captured route, a
parity-mirrored behaviour, the nav, or an allowlisted table's columns → golden re-capture
required (see 02 §0). Batch nav links for several new pages into one re-capture.

## 1. Traces / APM

| # | Requirement [must] | SOBS | Gap | Pri | Effort | Touch |
|---|---|---|---|---|---|---|
| T1 | Service list with RED (req/s, error %, latency percentiles) | ❌ only per-service `latency_p95_ms`, `trace_error_ratio` as derived signals on `/metrics`, computed over **all** spans (`schema.sql:398-418`), so not entry-span RED | No service catalog | **P0** | M | add: `/traces/services` (spec 03). Zero re-capture: the path is under `/traces/` so base.html's prefix nav sync highlights Traces, and the handler renders with endpoint `view_traces`; nav/cross-links deferred to one batched re-capture |
| T2 | Service page: requests/errors/latency timeseries, Apdex | ❌ | No per-service dashboard | **P0** | M | add (spec 03, `?service=`); Apdex formula is a SOBS choice |
| T3 | Endpoint/resource table per service (sortable p50/p95/p99, error %, total time) + endpoint page with latency histogram | ❌ | | **P0** | M (with T1/T2) | add (spec 03, `?service=&resource=`) |
| T4 | Service map / dependency graph incl. inferred DB/HTTP/queue nodes, edge RED | ❌ | Spec 07: `/traces/map` (PR 1) from a parent/child self-join (works before T18; HTTP externals need T18), whole-trace hash sampling + `max_rows_in_join` guard against the 768 MB chDB cap; focus mode, edge page, resource map, Dependencies card on spec 03's service page (PR 2) | P1 | M | add, no re-capture (`/traces/map`, endpoint `view_traces`); the link from `/traces` joins spec 03 §9 |
| T5 | Trace explorer: trace-level (root span) list, filter by duration/status/kind/any attribute, numeric ranges | 🟡 span list; filters service/trace id/time/regex-on-SpanName only | Spec 05: `key:value` compiler (PR 1, shared with spec 06 and spec 01's `log.query`), `/traces/explore` span list + trace list (two-step: matching trace ids, then whole-trace stats with a 1 h pad) (PR 2) | P1 | M | add, no re-capture (`/traces/explore`, endpoint `view_traces`); the link from `/traces` joins spec 03 §9's batched re-capture |
| T6 | Trace facets with value counts; group-by timeseries / top list / table | ❌ | Spec 05: one-scan facet query (`arrayJoin` of `(UInt8, String)` tuples + `LIMIT 5 BY`) in PR 2; timeseries/top list by one group key with click-drag zoom in PR 3 | P1 | M | add, no re-capture |
| T7 | Saved searches | ✅ saved reports (README) | — | — | — | — |
| T8 | Live search (last 15 min) | ✅ `/tail` SSE + live modes | — | — | — | — |
| T9 | Trace view waterfall | ✅ `traces_detail.go` | — | — | — | — |
| T10 | Flame graph, span list summary (% exec time by service/resource), in-trace span search | ❌ | Spec 08: new `/traces/view?trace_id=` (PR 1) with header + service breakdown bar, flame graph (greedy non-overlapping rows, ECharts `custom` series + `dataZoom`), span list, per-trace Map (A2, reusing `peer_rules.go`); exec time = exclusive self time over Σ self (SOBS definition). In-trace search via spec 05 `compileKV` (PR 3) | P1 | M | add, no re-capture (`/traces/view`, endpoint `view_traces`); the "Flame graph" button on the captured waterfall is spec 08 PR 4 = all 11 `get__traces*` cases (the raw-span JS sits outside `{% if trace_detail %}`) |
| T11 | Span info: error message + stack trace (exception events), SQL formatting | 🟡 raw span attributes shown; **span events are never stored** (see T18) | Spec 08 PR 2: opt-in `detail=1` on `/api/traces/span/<id>` adds events, links, an error summary (event → span attrs → `StatusMessage`) and `formatSQL`, built as ordered objects and derived after masking. Error summary from attributes and SQL work before T18; events after | P2 | S | none for PR 2 (the 4 captured raw-span cases don't send `detail`); the waterfall panel using it joins PR 4 |
| T12 | Logs tab in trace view | ✅ related logs + incident view | — | — | — | — |
| T13 | Deployment tracking: requests/errors/latency by `service.version`, versions table, new errors per version | ❌ (`service.version` unused in UI) | Versions table (requests, error %, p95, first/last seen per `ResourceAttributes['service.version']`) is in spec 03. Spec 10 PR 3 replaces its query with a 30-day lookback history: new error types (the `/errors` `GroupType` key) and new endpoints vs. the previous version by first seen, req/s and error % by version, first-seen deploy markers (+ optional release-registry markers). PR 4 adds `/traces/services/compare` | P1 | M | none for PRs 3–4 (new pages / spec 03's uncaptured page) |
| T14 | Env scoping (`deployment.environment[.name]`) across pages | ❌ | Spec 10 PR 1: one `svcTagEnvExpr`/`svcTagVersionExpr` per map column (shared with spec 05/06's `env:`/`version:`), `env` URL param (none = all, `none` = untagged), env list. PR 2 scopes the new pages of specs 03–07. Captured `/traces`, `/logs`, `/errors` get it in PR 5 (handler + selector + hidden inputs together). Metrics only after spec 02 PR B, raw tables only | P1 | M | none for PRs 1–4; PR 5 joins spec 03 §9 (changes `get__traces*`, `get__logs*`, `get__errors*`) |
| T15 | APM monitors (latency/error rate per service/endpoint) | 🟡 derived-signal conditions per service only; no evaluator loop (see A1) | | **P0** (via A1–A2) | — | — |
| T16 | Ingestion sampling, retention filters, indexed vs ingested spans | ⛔ SaaS cost control; SOBS stores everything until TTL | — | — | — | — |
| T17 | Profiler, database monitoring, security, network, synthetics, automatic ML anomaly detection, AI investigations | ⛔ out of scope (anomaly + AI assistant already cover the spirit) | — | — | — | — |
| T18 | OTLP span fields stored faithfully (kind, events, links, status message, scope) | 🐞 `ingestOTLPTraces` (`otlp_ingest.go:300-360`) takes `SpanKind` from a `span.kind` **attribute** (else `INTERNAL`) and ignores the OTLP `kind` field. It never writes `Events`/`Links`: the columns exist (`schema.sql:40-50`), but only `/v1/ai` writes them, and empty (`handlers_v1_ingest.go:213`). `StatusMessage` comes from a `status.message` attribute, not the OTLP `status.message` field. `ScopeName`/`ScopeVersion` are always empty. So exceptions recorded the OTel-spec way (an `exception` **event**) are lost, and the synthetic error row (`otlp_ingest.go:380-405`) falls back to `SpanError`/the span name | Map `kind` 1–5 → `INTERNAL/SERVER/CLIENT/PRODUCER/CONSUMER`, falling back to the attribute, then `INTERNAL`. Write `Events`/`Links` Nested. Read `status.message`. Fill scope. Make the synthetic error row prefer `exception` event attrs | **P0** (prerequisite for T1–T3 entry-span RED, T4 edges, T11) | S | expected **none**: the captured `post__v1_traces__ingest` payload has no kind, events, or scope; `seeds.tar.gz` holds no OTLP payloads; the fixture store is pre-built. Replay confirms (spec 02 PR A) |

## 2. Logs

| # | Requirement [must] | SOBS | Gap | Pri | Effort | Touch |
|---|---|---|---|---|---|---|
| L1 | Search syntax: `key:value`, `@attr:`, AND/OR/-, quoted phrases, wildcards, numeric ranges, `@attr:*` exists | 🟡 regex on body + raw SQL WHERE + `has_tag()` | No friendly attribute query language | P1 | M | add, no re-capture: spec 06 PR 1 (`logKVProfile` on spec 05's compiler; status = `SeverityNumber` buckets, `@k` always `LogAttributes[k]`) + PR 2 (`/logs/explore`, endpoint `view_logs`) |
| L2 | Facets panel: top values + counts for any attribute key, click to filter | 🟡 counts only for level / service / tags | Generic attribute facets (key catalog exists in `sobs_log_attr_keys`) | P1 | M | add, no re-capture: spec 06 PR 2 (one-scan facets, 7 fixed + 5 user keys) |
| L3 | Log volume timeseries (stacked by level) above the list | ❌ | | P1 | S | add, no re-capture: spec 06 PR 2 (on `/logs/explore`, exact-window bars; its sum replaces `COUNT(*)`). On `/logs` itself it would re-capture 17 cases (deferred) |
| L4 | Analytics: count / unique / avg / pXX grouped by attribute as timeseries, top list, table | ❌ (only via `/query` SQL) | | P1 | M | add, no re-capture: spec 06 PR 3 (`viz=timeseries` and `viz=toplist` on `/logs/explore`, builders shared with spec 05 PR 3 via `exploreSource`) |
| L5 | Patterns: cluster, counts, scope-to-pattern filter | 🟡 on-demand top patterns, display-only | Click-to-filter, pattern trend | P2 | S | add, no re-capture: spec 06 PR 4 (SQL fingerprint used for both grouping and the `pattern:` filter, newest-10 000 sample, trend via the volume chart or `group=pattern`) |
| L6 | Live tail | ✅ | — | — | — | — |
| L7 | Saved views | ✅ saved reports | — | — | — | — |
| L8 | Parsing pipelines: regex/grok extract to attributes, JSON-in-body parse, status/service/trace remap | ❌ tag rules only label | | P1 | M | add, no re-capture: spec 09 PR 3 (ingest stage on `/v1/logs` only; `json`/`regex` (RE2)/`remap`/`remove` processors; config in the `sobs_app_settings` key `logs.config`, cached; fail open; `/settings/logs`, endpoint `view_settings`). Filters use spec 05's language via a Go `matchKV` (spec 09 PR 2, chdb differential test) |
| L9 | Logs → metrics (count or numeric attr, group by attrs) | 🟡 fixed derived signals only | User-defined log metrics | P1 | M | add, no re-capture: spec 09 PR 5 (arrival-minute accumulator, one delta row per series per minute into `otel_metrics_sum`/`_histogram` so the `avgState` 1 m rollup stays exact; `logs.` name prefix; ≤ 1000 series per metric per minute; flusher from `startBackgroundWorkers`) |
| L10 | Exclusion filters / sampling at ingest (drop DEBUG, health checks) | ❌ | Cheap volume control for 1 GB box | P1 | S | add, no re-capture: spec 09 PR 4 (first match decides, percent with trace-consistent deterministic sampling; excluded logs still feed log metrics and `/tail`, but lower derived `log_volume` and hide from spec 01's `log` monitor) |
| L11 | Log monitor (query count over window ≥ threshold) | 🟡 via tag condition (needs tag rule) | Direct query-based condition | **P0** (via A2) | — | — |
| L12 | Surrounding-context view for a log line | ❌ | | P2 | S | add, no re-capture: spec 06 PR 2 "context" link per row (same service, ±60 s, oldest first) |
| L13 | Indexes, quotas, archives/rehydration | ⛔ (single TTL + S3 backup covers needs) | — | — | — | — |
| L14 | Log timestamp fallback | 🐞 `ingestOTLPLogs` uses `timeUnixNano` only (`otlp_ingest.go:256`), so `0` lands at 1970. `observedTimeUnixNano` is never read, although the OTel spec says to use it when `timeUnixNano` is unset | Fall back to `observedTimeUnixNano`, then `now()` | P2 | S | mod, folded into spec 09 PR 1. Verified golden-neutral: all 5 captured OTLP log records (JSON, gzip, protobuf) carry a non-zero `timeUnixNano` |
| L15 | Tag search in the logs SQL filter (SOBS-only feature) | 🐞 `has_tag('k','v')` never matches. `translateLogsSQLWhere` (`handlers_pages_logs_errors.go:258-266`, copied in `fix_mutations1.go:59`) compares raw `MD5(concat(…))` (`FixedString(16)` bytes) with `sobs_record_tags.RecordId`, which holds the 32-char **hex** id (`recordIDForLog`). Evidence: the `logsview` seed tags RecordId `2522e783…`, which is exactly the hex MD5 of `api`, `2023-06-01 12:00:00.100000000`, `trace-aaa`, `span-0001` joined by the pipe character (the first seeded log, `toString(Timestamp)` format, the `recordIDForLog` key order), and captured `get__logs__logsview_sql_hastag` shows "No logs found" while `get__logs__logsview` shows that log | Wrap in `lower(hex(MD5(…)))`, as `errorIDExpr` does (`handlers_static.go:80`). Unexecuted; the re-captured replay decides (the seeded tagged log must then appear) | P1 | S | mod, **re-capture** (`get__logs__logsview_sql_hastag` changes; mirrors an app.py bug). Batch with spec 00 or spec 03 §9 |
| L16 | `/logs?analyze=1` memory bound | 🐞 the analysis reads **every** matching row into Go (`SELECT SeverityText, ServiceName, Body, LogAttributes FROM otel_logs <where>` with no `LIMIT`, `handlers_pages.go:2520`), and `/logs` has no default time window, so `analyze=1` with no filter loads the whole table on a ~1 GB box | Add a bare `LIMIT 10000` (an arbitrary 10 000 rows). Not `ORDER BY Timestamp DESC`: `computeAdvancedLogAnalysis` breaks count ties by first-seen row order, so reordering the 6 seeded rows would change `get__logs__logsview_analyze` | P2 | S | mod, expected golden-neutral with the bare `LIMIT` (6 seeded rows); replay decides |
| L17 | OTLP log `severityNumber` | 🐞 `ingestOTLPLogs` reads only `severityText` (default `INFO`, `otlp_ingest.go:247`) and never the `severityNumber` field, so a record with `severityNumber: 17` and no text is stored as INFO/9. The OTLP log data model makes both fields optional, so a sender may set only the number | When the text is empty, map the number by OTLP ranges (1–4 TRACE … 21–24 FATAL), decoded leniently (number, numeric string, enum name); keep `SeverityNumber = severityNumber(level)` so spec 06's status buckets hold | P1 | S | mod, spec 09 PR 1. Verified golden-neutral: `grep -c severityNumber go/testdata/manifest.json` → 0, and the protobuf case has no field 2 |

## 3. Metrics

| # | Requirement [must] | SOBS | Gap | Pri | Effort | Touch |
|---|---|---|---|---|---|---|
| M1 | All OTLP metric types ingested faithfully | 🐞 exp-histogram + summary become **value-0 gauges at now() with empty attrs** | Exp-histogram → explicit buckets in `otel_metrics_histogram`; summary → quantile gauges + `_sum`/`_count` (spec 02 §B2–B4, zero DDL) | **P0** | S–M | expected none (no captured exp-hist/summary payload) |
| M2 | Resource attributes / host tags queryable on metrics | ❌ dropped at ingest; `k8s_status.go:382,417` and the raw-window pin filter already expect `k8s.*` in `Attributes` | Merge resource and scope attrs (except `service.name`) into `Attributes` and keep `AttrFingerprint` unchanged (spec 02 §B1). A separate column is deferred (D3) | **P0** | S | expected none (captured payload's only resource attr is `service.name`) |
| M3 | Counter semantics (rate/delta for monotonic cumulative sums) | 🐞 1-min rollup averages cumulative values; spec 01's first `rate` sketch interleaves pods | Read-time per-instance `counterRateSQL` over raw tables (48 h ceiling, spec 02 §B5); rollup rework deferred (D1/D4) | **P0** | M | add (helper); D4 is mod |
| M4 | Histogram/distribution percentiles (p50/p95/p99) | ❌ rollup keeps mean only; chart "p95/p99" template is mean+3σ 🐞 | Storage contract in spec 02 §B6. Query side in spec 04 PR 3: one SQL snapshot per series per bucket, then Go `histDelta`/`histMerge`/`histQuantile` (Prometheus conventions, merge-then-quantile per group, 7 exact test vectors) | **P0** | M | add, no re-capture (`/metrics/explorer`) |
| M5 | Metrics explorer: pick metric, scope by attr, group by attr, space agg sum/avg/min/max, rollup interval, export to dashboard | 🟡 `/metrics/anomaly?metric=` drills into one known metric (1-min avg per fingerprint + anomaly band); `/metrics` = derived signals; builder filters by fingerprint only | Spec 04 PR 2 (gauges/up-down sums, rollup then space agg, one group-by key, top 20, single-series export via the existing `add_chart` form) + PR 3 (counter rate via `counterRateSQL`, histograms; needs spec 02 PR B) | **P0** | M | add, no re-capture: new sibling route rendered with endpoint `view_metrics`; `/metrics/anomaly` is captured (7 cases), so it only gets a link in the batched re-capture |
| M6 | Metrics catalog: name, type, unit, description, attribute keys, series count, last seen | ❌ | Spec 04 PR 1 `/metrics/catalog`: cheap-column union over the 3 raw tables (series = `uniq(AttrFingerprint)`, labelled as such); attr keys + exact per-instance series on the explorer header | P1 | S | add, no re-capture |
| M7 | Functions: arithmetic `a/b`, timeshift compare, top N | ❌ outside raw SQL | Top 20 groups in spec 04; timeshift/arithmetic sketched in spec 04 §10 (deferred; 1 d/1 w timeshift needs > 48 h raw data) | P2 | M | add |
| M8 | Exemplars (metric → trace) | ❌ | | P2 | M | mod |
| M9 | Ingest from Prometheus/StatsD | ⛔ via OTel Collector bridge (README) | Docs only | — | — | — |
| M10 | Cardinality controls (tag allowlist/blocklist) | ⛔ (show series count in M6 instead) | — | — | — | — |

## 4. Monitors / alerting

| # | Requirement [must] | SOBS | Gap | Pri | Effort | Touch |
|---|---|---|---|---|---|---|
| A1 | Monitors evaluate continuously on their own | ❌ needs external cron → `POST /api/notifications/check`; no CronJob shipped in `k8s/` or compose | Built-in evaluator loop (skip when `cfg.Parity`, like other workers) | **P0** | S | add (background worker; endpoint unchanged) |
| A2 | Monitor types: metric threshold on any metric, log query count, APM latency/error per service/endpoint | 🟡 derived signals + tag counts only | New condition types | **P0** | M | add (condition types) + mod (settings UI) |
| A3 | Alert state machine OK/WARN/ALERT, recovery notification, history | ❌ (cooldown + send log only) | Spec 01 phase C: state in `sobs_app_settings` keys `alerts.state.<RuleId>`, written on transitions only (zero-DDL; a new table would never reach existing installs, X5) | P1 | M | add, zero-DDL |
| A4 | Change monitor (abs/% change vs previous window) | ❌ | | P2 | S | add |
| A5 | Per-group multi-alert (one alert per service/attr value) | ❌ (not a [must] requirement, but standard) | | P2 | M | add |
| A6 | Anomaly monitor | ✅ anomaly rules + derived signal anomaly | — | — | — | — |
| A7 | Mute / downtime | ❌ | | P2 | S | add |

## 5. Cross-cutting

| # | Capability | SOBS | Gap | Pri | Effort | Touch |
|---|---|---|---|---|---|---|
| X1 | OTLP/gRPC receiver (SDK default on 4317) | ❌ HTTP served on 4317 | Either gRPC or loud docs + HTTP on 4318 | P2 (decide) | M | add — conflicts with "no grpc" dep stance (`go/go.mod:15`) |
| X2 | Doc/code mismatch: traces regex says "span name and attributes", code filters SpanName only | 🐞 | Fix doc or code | P0 | S | mod |
| X3 | Chart builder `otel_traces` source uses non-existent `TimestampTime` (`chart_builder_sql.go:179-183`; only such use on traces) | 🐞 (static read; tests assert SQL text only) | Use `Timestamp`; add a chdb-tagged execution test | P0 | S | mod. Captured: `post__api_dashboards_spec_compile__tmpl_derivedsignal_traces` returns the compiled SQL verbatim (`go/testdata/manifest.json:5266`) |
| X4 | Trace detail already overlays metric windows (`v_otel_metrics_signal_context`) | ✅ | Reuse for infra correlation (T-side), don't rebuild | — | — | — |
| X5 | Schema upgrades reach existing installs | ❌ `ensureSchema` (`schema.go:16-31`) applies `schema.sql` only when `otel_logs` is missing. It is a strict no-op on every existing store and on the golden fixture, and no migration step exists, so new tables, columns, views, or MVs reach fresh installs only | An `applySchemaUpgrades()` next to `applyRawMetricsRetention` (`server.go:83`): idempotent `CREATE … IF NOT EXISTS` / `ADD COLUMN IF NOT EXISTS`, skipped under `cfg.Parity`, failures logged. Ingest must not depend on objects that might be missing. Design it in the first spec that truly needs DDL (spec 02 is zero-DDL by design) | P1 (enabler) | S | add |

## 6. What SOBS has beyond the requirements (keep, don't regress)

Single container, NL→SQL query page, raw-SQL dashboards, incident evidence view, AI assistant,
GitHub work-item automation, CVE enrichment, AI-call transparency, RUM + web traffic in the same
box, per-tenant data sovereignty.

## 7. Prioritized spec backlog (all 11 specs + prompts written)

**Implementation order is PR-level and lives in [04_IMPLEMENTATION_ROADMAP.md](04_IMPLEMENTATION_ROADMAP.md)**
(dependency waves, shared files, the three serialized re-captures). This table ranks specs by
(user impact × cheapness); it was the writing order, not the merge order. Each line becomes one spec in `specs/` and one prompt in
`prompts/` (same basename). Write each spec + prompt pair together, P0 first (orders 1–5), 2–3
pairs per iteration; orders 6–11 are stretch. Every prompt must tell the implementing agent about
the golden corpus / nav / 85 % coverage constraints in 02 §0. Existing designs to reference, not re-spec: `docs/DERIVED_SIGNALS_ANOMALY_DESIGN.md`
(signal contract), `docs/CHART_TEMPLATES_DESIGN.md` (dashboard model),
`docs/KUBERNETES_METRICS_RETENTION_WINDOW_DESIGN.md` (pinned raw windows).

| Order | Spec file | Covers | Pri |
|---|---|---|---|
| 1 | `specs/00_quick_fixes.md` | X2, X3, chart "percentile" mislabel (M4 part) | P0 |
| 2 | `specs/01_alert_evaluator_and_monitor_types.md` | A1, A2, L11, T15 (+ A3 state as phase 2) | P0 |
| 3 | `specs/02_otlp_ingest_fidelity.md` ✅ written | M1, M2, M3 (read-time rate helper), M4 (storage contract) + **T18** (span kind/events/links/status). Two independent PRs, both zero-DDL and expected golden-neutral; T18 (PR A) first, because it is cheap, completes 03/05/07/08 (they work before it, degraded) **and lets spec 01's `apm` condition type ship without a warning**. Land PR A before spec 01 phase B if possible | P0 |
| 4 | `specs/03_service_catalog_and_red.md` ✅ written | T1, T2, T3 (+ T13 versions table). PR 1 adds `/traces/services` with no golden re-capture and no DDL, and works before T18 (root spans only, `—` for downstream-only services). PR 2 (nav + cross-links) is batched with specs 04/05 into one re-capture. Amends spec 01's `entrySpanPredicate` to exclude root CLIENT spans (`/v1/ai`, AI helper) | P0 |
| 5 | `specs/04_metrics_explorer_and_catalog.md` ✅ written | M6 (PR 1 `/metrics/catalog`), M5 (PR 2 `/metrics/explorer` gauges + export), M4 query side + counter rates (PR 3, **after spec 02 PR B**: per-instance identity needs merged resource attrs). All zero-DDL, no re-capture; links from captured pages join spec 03 §9's batched re-capture. Amended spec 02 §B5: `counterRateSQL(rateQuery)` takes explicit bounds + step (spec 01 passes now−window, now, 60 s). M7 sketched, deferred | P0/P1 |
| 6 | `specs/05_trace_explorer_search_and_facets.md` ✅ written | T5, T6 + the shared `key:value` compiler. PR 1 `kvquery.go` (no route; quote-free `?`-only output, `kvAppend` parenthesizes, `ifNull` keeps keyless spans under `NOT`, fuzz-seed tests), PR 2 `/traces/explore` lists + facets + key autocomplete from `sobs_log_attr_keys` (`RecordType='span'`), PR 3 timeseries/top list. All zero-DDL, no re-capture; PR 4 links join spec 03 §9 | P1 |
| 7 | `specs/06_logs_query_facets_analytics.md` ✅ written | L1, L2, L3, L4, L5 (+ L12 as a link). PR 1 `logKVProfile` (needs spec 05 PR 1; unblocks spec 01's `log` query field), PR 2 `/logs/explore` volume chart + list + facets, PR 3 analytics on a shared `exploreSource`, PR 4 patterns (one SQL fingerprint for grouping and filtering). All zero-DDL, no re-capture; PR 5 links join spec 03 §9. Found L15 (`has_tag()` never matches) and L16 (unbounded `analyze=1`) | P1 |
| 8 | `specs/07_service_map.md` ✅ written | T4 (+ spec 03's deferred dependency table and time share). PR 1 `/traces/map` graph + edges table: service edges from an `ANY LEFT JOIN` child→parent (callee-side numbers, `(unknown)` caller for orphans), inferred `db:`/`queue:`/`llm:`/`peer:`/`http:` nodes from leaf client spans via one Go rule table (SQL + Go evaluators; `http:` gated on CLIENT kind, so after T18). Pre-count + whole-trace sampling + `max_rows_in_join`. PR 2 focus/edge/resource modes. All zero-DDL, no re-capture; PR 3 link joins spec 03 §9. Per-trace map → spec 08 | P1 |
| 9 | `specs/08_trace_view_flamegraph.md` ✅ written | T10, T11 + A2 per-trace map. PR 1 `/traces/view` (flame graph, span list with SOBS-defined exec time, Map tab using `peer_rules.go`, the shared home for spec 07's rule table), PR 2 `detail=1` span info (events/links/error/formatted SQL, masked), PR 3 in-trace search (needs spec 05 PR 1). All zero-DDL, no re-capture; PR 4 (button on the waterfall, `detail=1` in its panel) joins spec 03 §9 and changes all 11 `get__traces*` cases | P1 |
| 10 | `specs/09_log_pipelines_exclusion_and_log_metrics.md` ✅ written | L8, L9, L10 (+ L14, L17). PR 1 ingest fallbacks (no deps), PR 2 `parseKV` + Go `matchKV` with a chdb differential test (needs spec 05 PR 1 and spec 06 PR 1), PR 3 ingest stage + pipelines + `/settings/logs`, PR 4 exclusion, PR 5 log metrics. Order fixed: pipelines → exclusion → insert/tags → log metrics on all rows (after the write succeeds, so client retries don't double-count). All zero-DDL (`sobs_app_settings` key `logs.config`), no re-capture; PR 6 (link from `/settings`) joins spec 03 §9 | P1 |
| 11 | `specs/10_service_tagging_and_deployments.md` ✅ written | T13, T14. PR 1 `svctag_sql.go` (shared env/version expressions, `svcTagScope`, env list) + `/v1/errors` top-level `version`/`environment`, PR 2 scope on the new pages, PR 3 version history / new error types / by-version charts / deploy markers on spec 03's service page (30-day lookback, "previous" = next-earlier first seen), PR 4 two-version compare page. All zero-DDL, no re-capture; PR 5 (scope on `/traces`, `/logs`, `/errors`) joins spec 03 §9. **Backlog complete** | P1 |

Shared building block worth designing once (designed in spec 05 §2, reused by 06 and 01): a small
**`key:value` query → chDB SQL compiler** (reserved keys `service`, `status`/`level`, `env`,
`version`, `trace_id`; `@attr` → Map lookup across Span/Log/Resource attributes; `-`, `OR`,
quotes, `*` wildcards, `>`/`<`/`[a TO b]`), with parameterized output only.
