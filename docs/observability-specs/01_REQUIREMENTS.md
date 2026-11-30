# 01 — Requirements: basic observability

What SOBS must provide for **APM/traces, Logs, Metrics** (and the monitors on top). The specs
are written against this list.

- **[must]** — SOBS must provide it. These items drive P0/P1 work.
- **[optional]** — not required. Listed so we skip them consciously; built only when cheap.

---

## A. APM / distributed tracing

### A1. Service list & service page (RED metrics)
- [must] Service catalog → per-service page.
- [must] Requests & errors timeseries (hits, errors, errors/s, % error rate).
- [must] Latency percentile timeseries; resource columns offer avg, p75–p99, max.
- [must] Apdex score over time.
- [must] Resources (endpoints/operations) table, sortable by requests, latency percentiles, error
  rate, total time; configurable columns.
- [must] Resource side panel: per-endpoint graphs + span summary.
- [must] Monitors panel on service page + "suggested monitors" per service type.
- [must] Export any service graph to a dashboard.
- [optional] Latency by version / error / distribution with day-over-day & week-over-week compare.
- [optional] "Avg time per request" downstream breakdown (% time in each dependency).
- [optional] Health status roll-up, automatic anomaly overlays, SLO/incident/security summary cards.

### A2. Service map / dependencies
- [must] Upstream/downstream dependency map built from span parent/child + peer attributes,
  edges annotated with request count, error rate, latency.
- [must] Inferred services (DB, queue, third-party HTTP) from client-span peer attributes
  (database name/system, messaging destination, remote host). The OTel attributes used, such
  as `db.system` and `server.address`, are SOBS-side mapping choices.
- [must] Dependency table + side panel scoped to calls service→dependency, with per-query
  breakdown for DBs.
- [must] Resource-level dependency map.
- [must] Per-trace "trace map" (services in one trace, % exec time per node, errors in red).
- [optional] Path focus (set start/end node), operation-name grouping, automatic cross-service issue detection.

### A3. Trace Explorer & query syntax
- [must] Free-text + `key:value` search over any span tag; reserved attrs without `@`
  (`env`, `service`, `resource_name`, `status`), custom attrs with `@`.
- [must] Boolean `AND`/`OR`/`-`, wildcards (`service:web*`), numeric comparisons and ranges
  (`@http.response_time:>100`, `@http.status_code:[400 TO 499]`).
- [must] Autocomplete of keys and values.
- [must] Facets: auto-created per attribute, show distinct values + counts, click to filter.
- [must] Add any attribute as a list column.
- [must] Visualizations of the query: list, timeseries, top list, table (group by tag,
  count / percentiles of duration).
- [must] Click-drag zoom on chart; list traces behind a selected range.
- [must] Saved searches (query + columns + time range); time presets.
- [must] Live search (last 15 min, unsampled) with pause/play.
- [optional] Span-type scoping (entry / root / all), trace groups by ≤4 dims, `parent()`/`root`
  group-by, automatic tag-outlier detection, trace patterns, AI assistant.

### A4. Trace view
- [must] Flame graph (default) with zoom/pan/minimap; group/color by service/host.
- [must] Waterfall (row per span, relative + absolute duration, HTTP status, collapse).
- [must] Span list (group by service/resource, sort by count, avg duration, exec time, % exec
  time). Exec time and the handling of concurrent
  child spans are defined in spec 08 §4.
- [must] In-trace span search (free text over service/resource/operation name, key:value, ranges
  such as `duration:>200ms`, no wildcards; an Errors checkbox).
- Per-trace map details: service nodes show % of total execution time;
  inferred services have a dashed outline; an entry-span error gives the node a red border; an
  exit-span error turns the outgoing edge red; nodes are duplicated to avoid cycles.
- [must] Span info: all tags, error message + stack trace, SQL formatting; click tag → add to
  query.
- [must] Trace header with root service/resource, duration, start, permalink.
- [must] Logs tab (logs correlated by trace_id, marked on the flame graph).
- [optional] Infrastructure / processes / network / security / profiles tabs; span links tab;
  focus-on-subtree; >100 MB trace preview.

### A5. Ingestion, sampling, retention, span-derived metrics
- [must] Ingestion and retention are separately controllable stages.
  (Note: the dependency map and "avg time per request" may be built on *sampled* spans and
  upscaled; whether RED charts use pre-sampling counts is left to the specs.)
- [must] Ingestion controls: global + per-service sampling rates.
- [must] Retention filters: tag-based rules deciding which spans are indexed/searchable;
  default "intelligent" filter keeps errors, latency outliers, rare endpoints.
- [optional] Remote (UI-driven) sampling config, span-based custom metrics, span processing
  pipelines, usage dashboards.

### A6. Endpoint / resource page
- [must] Auto dashboard per endpoint: requests, errors, latency, Apdex.
- [must] Latency distribution histogram with percentile markers.
- [must] Traces list pre-filtered to the endpoint.
- [optional] Span summary table (avg spans per trace, % exec), frontend impact (RUM), endpoint
  definition.

### A7. Deployment tracking
- [must] Reserved `version` tag on traces/logs/metrics ("service tagging":
  `env`, `service`, `version`).
- [must] Requests and errors by version (graphs) on service & resource pages; latency by
  version as a versions-table column.
- [must] "Versions deployed" table: first/last seen, new error types vs previous version,
  RPS, error rate, latency.
- [must] Filter traces by version.
- [optional] Two-version comparison page (errors new/fixed, endpoint deltas), automatic faulty
  deployment detection.
- Details (used by spec 10):
  - The versions section shows only when more than one version reports in the interval.
  - New error types are counted against the *immediately previous* version, with the caveat
    that "new" doesn't mean the version introduced them. "Time active" runs from the first to
    the last trace.
  - Graphs show requests and errors (total, per second, % error rate) by version. No
    latency-by-version graph and no deploy markers are required.
  - Comparison: any two versions within 30 days, defaulting to the previous version.
  - OTel mapping: `deployment.environment.name` (preferred) or the deprecated
    `deployment.environment` → `env`, `service.version` → `version`.
  - `env` is the mandatory primary tag; untagged data shows as `env:none`, and `env:*` shows all
    environments. A second primary tag (host/container tag, ≤ 100 values) is optional.
    Whether the selection persists across pages is not specified.

### A8. Correlation
- [must] Logs ↔ traces via injected `trace_id`/`span_id` + `env/service/version`.
- [must] Logs tab in trace view; log patterns on service page.
- [must] Infra correlation: host/container/pod metrics around the span time.
- [optional] RUM ↔ trace, synthetics ↔ trace, profiles ↔ trace, cost, security tabs.

### A9. Monitors / anomaly on APM data
- [must] APM monitors (on APM metrics or trace queries), creatable from the service page or a
  trace query.
- [optional] Automatic anomaly overlays & insights, SLOs, outlier tag analysis.

### A10. DB / external calls
- [must] Inferred DB/HTTP services; Queries tab (per-query duration list); SQL markup on DB
  spans; dependency side panel with per-query breakdown.
- [optional] Database Monitoring integration (connections, explain plans).

### A11. Other APM items (all [optional])
Continuous profiling, code hotspots, memory-leak tab, live (dynamic) instrumentation, application
security, runtime metrics tab, serverless auto-instrumentation, agentless (eBPF) service monitoring,
AI-assisted investigations. Error tracking would also be [optional], but SOBS already has an
Errors page, so it's covered in the matrix.

---

## B. Log Management

### B1. Ingestion & parsing pipelines
- [must] JSON logs auto-parsed; raw + JSON logs flow through ordered **pipelines** of
  **processors**, each pipeline gated by a filter query; nested pipelines.
- [must] Reserved attributes (`host`, `service`, `status`, `message`, `date`, `trace_id`) with
  preprocessing that maps alternate JSON keys onto them.
- [must] Processors: Grok parser, attribute remapper, date/message/status/service remappers,
  trace/span ID remapper, category (query → label), arithmetic, string builder, lookup table,
  URL parser, user-agent parser, GeoIP parser, array processors, decoder, exclude attribute.
- [must] Pipeline preview: run sample/live logs through proposed changes, show before/after.
- [must] Out-of-box integration pipelines per log source (clone to edit).
- [optional] Auto-processing of custom log formats, OCSF / threat-intel processors, pipeline RBAC.

### B2. Search syntax
- [must] Implicit AND, `OR`, `-` exclusion, quoted phrases, parenthesised groups
  (`env:(prod OR test)`).
- [must] Free text over message; `*:term` over all attributes.
- [must] `@attr:value` attribute search; reserved attrs without `@`.
- [must] Wildcards (`*`, `**`, `?`), numeric comparisons `>`/`<`, ranges `[400 TO 499]`,
  existence `@attr:*` / `-@attr:*`, array membership.
- [must] Saved views (query + columns + time range + facets).
- [optional] `CIDR()` IP filtering, calculated fields (`#field`).

### B3. Facets
- [must] Facet panel: distinct values + counts per attribute, click/checkbox filter;
  measures (numeric facets) with units (bytes, time) and min/max slider.
- [must] Create facet from a value in the log side panel.
- [must] Facet groups, aliasing to standard facets, hide/search facets.

### B4. Log Explorer views & analytics
- [must] List view (paginated, sortable columns, default sort by timestamp).
  (Log side panel / surrounding-context view: not a [must] requirement; see gap L12.)
- [must] Timeseries of count / unique count / measure, split by up to 3 facets
  (bar/line/area).
- [must] Top list, nested table (≤3 dimensions), pie, tree map.
- [must] Aggregations: count, count unique, min, max, avg, sum, percentiles of a measure.
- [must] Multiple queries + formulas (e.g. `a/b` error ratio); functions: rollup, timeshift,
  rate, smoothing, interpolation.
- [must] **Patterns**: cluster messages (sampled 10 k), grouped by status/service, scope-to-
  pattern filter, "kickstart grok rule from pattern", pattern inspector (value distribution
  of variable parts).
- [must] Export / "generate metric" from a query.
- [optional] Transactions (group logs by transaction ID), automatic insights for logs.

### B5. Live Tail
- [must] Near-real-time stream of all logs (indexed or excluded), post-pipeline, sampled under
  high volume, entered from time-range control.

### B6. Logs → metrics
- [must] Count metric for logs matching a query; distribution metric over a numeric attribute
  (count/min/max/sum/avg; percentiles optional), group-by attributes → metric tags; computed
  at ingest from the stream (not the index), 10 s granularity, 15 month retention.

### B7. Indexes, exclusion, retention, quotas
- [must] Multiple indexes with routing filters (first match wins), per-index retention.
- [must] Exclusion filters with 0–100 % sampling (per log or per attribute value, e.g. per
  trace_id), toggleable; excluded logs still reach live tail + log-metrics + archives.
- [must] Daily quota cap per index + warning threshold events.
- [optional] Archives to object storage + rehydration.

### B8. Correlation & monitors
- [must] Trace/span ID remapper links logs ↔ traces; trace-ID-consistent exclusion sampling.
- [must] Log monitor: alert when a log query exceeds a threshold over a window.
  (Per-facet group-by on log monitors: not required.)
- [optional] Log anomaly detection.

---

## C. Metrics

### C1. Types & semantics
- [must] COUNT, RATE, GAUGE, SET, HISTOGRAM (agent-side avg/count/median/p95/max),
  DISTRIBUTION (server-side, global aggregation).
- [must] Ingest from agent, StatsD, HTTP API, **OTLP**.
- [must] Units + descriptions as metadata.
- [optional] Distribution percentiles (sketch-based), threshold queries, stddev.

### C2. Query model
- [must] Scope by tags (`env:prod`), **space aggregation** (sum/min/max/avg) **by tag**, **time
  rollup** (avg/sum/min/max/count) with interval.
- [must] One series per group (e.g. per region).

### C3. Metrics Explorer & catalog
- [must] Metrics Explorer: pick any metric by name, scope by tag, space aggregation, group by,
  default "past 1 hour"; split graph per tag value; metrics silent >24 h hidden from the picker
  but typeable.
- [must] Export to dashboard / monitor / share link.
- [must] **Metrics Catalog / summary**: list active metrics with type, unit, interval, tag keys,
  reporting hosts/series count; filter by name or tag.
- [optional] Sessions, natural-language metric queries.

### C4. Functions
- [must] Arithmetic between metrics (`a / b`), rollup, timeshift (compare to previous period),
  rate/derivative, top/bottom N, exclusion, interpolation (fill), smoothing.
- [optional] anomalies(), outliers(), forecast(), regression, nested queries.

### C5. Monitors
- [must] Metric threshold monitor (warn/crit), change monitor (absolute/% change over window).
- [must] Log monitor (log count/threshold), APM monitor (APM metrics or trace queries).
- Multi-alert per group (one alert per tag value): standard behaviour, not counted as [must]
  here (gap A5, P2).
- [optional] Anomaly, forecast, outlier, composite, SLO burn-rate, automatic anomaly monitors.

### C6. Dashboards
- [must] Widgets share the Metrics-Explorer query syntax: timeseries, query value, top list,
  table, pie, tree map, split graph.

### C7. Cardinality management
- [optional] Cardinality controls (tag allowlist/blocklist, cardinality estimator), usage
  reporting. Irrelevant for single-user SOBS except a simple "series count per
  metric" readout.
