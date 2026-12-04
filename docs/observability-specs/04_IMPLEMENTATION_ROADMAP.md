# 04 — Implementation roadmap (PR order across specs 00–13)

This is the **authoritative implementation order**. It replaces the "implement in this order"
reading of [03 §7](03_GAP_MATRIX.md), which ranks *specs* by impact; this file orders *PRs*, because
most specs have PRs that can land long before the rest of the spec. One row = one PR, usually
one copy-paste block in `prompts/<same basename>.md`. No block: L16 (one line, the matrix row is
enough) and 01 C (optional; spec 01 Phase C is the brief). All of this is written as design only:
unless the §2 Status column says otherwise, no SQL or code in it has been executed.

## 1. Edge types

| Mark | Meaning | Effect on order |
|---|---|---|
| **H** (hard) | Won't compile, or gives wrong numbers, without the other PR | Must merge after it |
| **D** (degraded) | Correct but incomplete until the other PR lands; the page says so; no code change needed when it lands | No ordering. Don't wait |
| **C** (create-or-reuse) | Both PRs need a shared file (§3). Whichever merges first creates it with the exact names in §3; the other reuses it | No ordering. Rebase the second one |

Treating D or C edges as "depends on" serializes the plan for nothing. Every spec's ordering
paragraph agrees with this table; if one disagrees, the spec wins and this file is stale.

## 2. PR table

`R` = needs a golden re-capture (§4). Everything without `R` is zero-re-capture and zero-DDL by
design; the replay (`TestGoldenCorpus`, chdb) must pass unchanged.

`Status` is merge state as of 2026-12-03, not a check of acceptance criteria. `—` = no merge
recorded. Update the row in the PR that implements it.

| Wave | PR | What | H (hard) | D (degraded until) | R | Status |
|---|---|---|---|---|---|---|
| 1 | 00 | X2 help text, X3 `otel_traces` builder column, honest `time_series_percentiles` | — | — | **R1** | Merged (#1) |
| 1 | 01 A | Built-in alert evaluator loop | — | — | — | — |
| 1 | 02 A | T18 span fidelity (kind, events, links, status, scope) | — | — | — (replay decides) | Done in branch, not merged |
| 1 | 02 B | M1/M2 metric fidelity, `counterRateSQL` | — | — | — (replay decides) | — |
| 1 | 03 PR 1 | `/traces/services` catalog, service page, endpoint page | — | 02 A (root spans only) | — | — |
| 1 | 04 PR 1 | `/metrics/catalog` | — | — | — | — |
| 1 | 04 PR 2 | `/metrics/explorer` gauges, export | — | 02 B (pods with equal data-point attrs merge) | — | — |
| 1 | 05 PR 1 | `kvquery.go` compiler + `traceKVProfile` | — | — | — | Merged (#4) |
| 1 | 07 PR 1 | `/traces/map` | — | 02 A (no `http:` inferred nodes) | — | — |
| 1 | 08 PR 1 | `/traces/view` flame graph, span list, Map tab | — | 02 A (`http:` nodes) | — | — |
| 1 | 09 PR 1 | L14 timestamp + L17 `severityNumber` fallbacks | — | — | — | — |
| 1 | 10 PR 1 | `svctag_sql.go`, `/v1/errors` top-level `version`/`environment` | — | — | — | — |
| 1 | L16 | Bare `LIMIT 10000` on `/logs?analyze=1` (matrix row is the spec) | — | — | — (replay decides) | — |
| 2 | 01 B | `metric`, `log`, `apm` condition types | **02 A** (roadmap choice, below) | 02 B (`rate` sketch; two-pod test `t.Skip`) | **R2** | — |
| 2 | 04 PR 3 | Explorer counter rates + histogram percentiles | **02 B** | — | — | — |
| 2 | 05 PR 2 | `/traces/explore` lists, facets, autocomplete | **05 PR 1** | 02 A (`kind:` terms) | — | Merged (#5); amd64 CI run unconfirmed |
| 2 | 06 PR 1 | `logKVProfile`, `kvField.EnumLabel` | **05 PR 1** | — | — | — |
| 2 | 07 PR 2 | Focus mode, edge page, resource map, Dependencies card | **07 PR 1**, **03 PR 1** (card) | 02 A | — | — |
| 2 | 08 PR 2 | `detail=1` span info | **08 PR 1** | 02 A (events, links; error summary and SQL work today) | — | — |
| 2 | 08 PR 3 | In-trace search | **08 PR 1**, **05 PR 1** | — | — | — |
| 2 | 10 PR 3 | Version history, new error types/endpoints, by-version charts, deploy markers | **10 PR 1**, **03 PR 1** | 02 A (OTLP error types read `SpanError`) | — | — |
| 3 | 01 C | Alert state + recovery (optional) | **01 B** | — | R2 if ready together, else R3 | — |
| 3 | 05 PR 3 | Explorer timeseries / top list | **05 PR 2** | — | — | — |
| 3 | 06 PR 2 | `/logs/explore` volume, list, facets | **06 PR 1** | — | — | — |
| 3 | 09 PR 2 | `parseKV` (already split out by 05 PR 1) + Go `matchKV` + chdb differential test | **05 PR 1**, **06 PR 1** | — | — | — |
| 3 | 10 PR 4 | `/traces/services/compare` | **10 PR 3** | — | — | — |
| 4 | 06 PR 3 | Log analytics (`exploreSource`) | **06 PR 2** | — | — | — |
| 4 | 06 PR 4 | Patterns | **06 PR 2** (06 PR 3 only for `group=pattern`) | — | — | — |
| 4 | 09 PR 3 | Ingest stage, pipelines, `/settings/logs` | **09 PR 1**, **09 PR 2** | — | — | — |
| 4 | 10 PR 2 | `env`/`version` scope on the new pages | **10 PR 1** + each target page (03 PR 1, 04 PR 2, 05 PR 2, 06 PR 2, 07 PR 1); can land per page as each merges | 02 B (metrics env) | — | — |
| 5 | 09 PR 4 | Exclusion filters | **09 PR 3** | — | — | — |
| 5 | 09 PR 5 | Log-based metrics | **09 PR 3** | — | — | — |
| 6 | batch | Spec 03 §9 nav/link/scope batch (§4) | each item's target PR | — | **R3** | — |
| UI | 11 PR 1 | UI kit: `sobs-ui.css`, `sobs-ui.js`, `_ui_macros.html`, `windowLinks`/`windowLabel` | — | — | — | Merged (#3); prompt step 7 Playwright run unconfirmed |
| UI | 11 PR 2 | Explorer layout: query bar, facet rail, volume strip, compact rows, time pill | **11 PR 1**, per page **06 PR 2** / **05 PR 2** | 05 PR 3 (no traces strip) | — | Traces explorer done (#6); logs + strip pending |
| UI | 11 PR 3 | Row side panel, "add as column", no trace-id column | **11 PR 2** | 08 PR 2 (raw span only in the panel) | — | — |
| UI | 11 PR 4 | Kit on spec 03/04/07/08 pages: pill, synced charts, one colour per service | **11 PR 1** + each target page | — | — | — |
| UI | 12 PR 1 | `base.html` theme + grouped nav + header macro + chart theme; `/logs`, `/traces` rows, time label, empty state | **11 PR 1** | — | **R4** | — |
| UI | 12 PR 2 | Command palette + `/api/ui/palette` | **12 PR 1** | 03 PR 1 (service links go to `/traces?service=`) | — | — |
| UI | 13 PR 1 | Dashboard widget actions on hover, per-widget width | **12 PR 1** (kit CSS loaded by `base.html`) | — | rides R4 or a later re-capture | — |
| UI | 13 PR 2 | Dashboard `env`/`service` variables bar | **10 PR 1** | — | rides R3, R4 or a later re-capture | — |

**UI rows have no wave.** They come from [05_UI_LOOK_AND_FEEL.md](05_UI_LOOK_AND_FEEL.md) and
are a separate track: 11 PR 1 can start in wave 1, 11 PR 2–4 follow the feature PRs they style,
and none of them blocks a feature PR. Feature PRs that land after 11 PR 1 should call
`ui_assets()` and use the kit classes from the start, so 11 PR 4 has less to convert.

**Roadmap choice for 01 B.** Spec 01 allows shipping `apm` before T18 with a warning. Don't:
02 A is effort S, has no dependencies and lands in wave 1. Waiting for it lets 01 B ship all
three types in one PR with one re-capture, and without a warning to remove later (which would be
another re-capture). If 02 A stalls, fall back to spec 01's warning path.

**01 B and the `query` field.** Spec 01 B.2 reserves `query` in the stored condition but adds no
input for it. Wiring it (an input on `/settings/notifications` plus `compileKV(query,
logKVProfile)` at save and on each tick) needs 05 PR 1 and 06 PR 1 and changes the captured
settings page, so it joins the R3 batch. Don't make 01 B wait for the compiler.

**Waves are a ceiling, not a schedule.** A wave-2 PR can start the moment its H edges merge. The
P0 set (00, 01 A/B, 02 A/B, 03 PR 1, 04 PR 1–3) is complete at the end of wave 2.

## 3. Shared files (C edges)

Exact names are binding: a reuser greps for them, so a rename breaks the reuse.

| File | Symbols | First creator (whichever merges first) | Reused by |
|---|---|---|---|
| `go/cmd/sobs/urlmap_native.go` | `init()` adding `endpointPaths[...]` | any new-page PR: 03 PR 1, 04 PR 1/2, 05 PR 2, 06 PR 2, 07 PR 1, 08 PR 1, 09 PR 3, 10 PR 4 | all of them; one line each (`view_services`, `view_metrics_catalog`, `view_metrics_explorer`, `view_trace_explore`, `view_log_explore`, `view_service_map`, `view_trace_view`, `view_logs_settings`, `view_service_compare`) |
| `go/cmd/sobs/page_window.go` | `pageWindow`, `seriesBounds`, `bucketAxis` (spec 03 §3.5) | 03 PR 1 or 04 PR 2 (or 05 PR 2 / 06 PR 2 / 07 PR 1 if first). **Exists:** created by 11 PR 1 | 04, 05, 06, 07, 10 PR 3. `fillBuckets` (zero-fill) stays in `handlers_services.go` |
| `go/cmd/sobs/apm_sql.go` | `entrySpanPredicate` (spec 03 §3.1, root CLIENT excluded) | 03 PR 1 or 01 B (or 05 PR 2). **Exists:** created by 05 PR 2 | 01 B, 03, 05 (`scope=entry`), 07, 10 PR 3 |
| `go/cmd/sobs/kvquery.go` | `compileKV`, `kvAppend`, `kvField`, `traceKVProfile`; `parseKV` in `kvquery_parse.go` | 05 PR 1 only | 06 PR 1 (`logKVProfile`, `EnumLabel`), 06 PR 4 (`kvPattern`), 08 PR 3 (`traceViewKVProfile`), 09 PR 2 (`matchKV`, reuses `parseKV`), R3 (01 `query`) |
| `go/cmd/sobs/svctag_sql.go` | `svcTagEnvExpr`, `svcTagVersionExpr` (then `svcTagScope`, `parseSvcTagScope`, `svcTagEnvValues` in 10 PR 1) | 10 PR 1 or 05 PR 1 (05 PR 1 creates only the two expression funcs). **Exists:** the two funcs, from 05 PR 1 | 05 PR 1 (`env:`/`version:` terms), 06 PR 1, 10 PR 2–5 |
| `go/cmd/sobs/peer_rules.go` | `peerRules`, `peerKeySQL`, `peerKeyGo` | 07 PR 1 or 08 PR 1 | the other |
| `go/cmd/sobs/explore_source.go` | `exploreSource`, step A/B/top-list builders | 05 PR 3 or 06 PR 3 | the other refactors onto it, keeping the first one's tests green |
| `go/cmd/sobs/metrics_query.go` | `counterRateSQL(rateQuery)` | 02 B only | 04 PR 3, 01 B's `rate` (after 02 B), and spec 09 PR 5 delta rows read through it |
| `go/cmd/sobs/log_fingerprint_sql.go` | `logFingerprintSQL` (pinned contract, spec 06 §2.5) | 06 PR 4 only | `pattern:` terms in 01 `query` |
| `templates/_svctag_scope.html` | env/version selector partial (prompt 10, PR 2 step 1) | 10 PR 2, or 10 PR 4 / R3's 10 PR 5 / 13 PR 2 if one lands first | the others |
| `go/cmd/sobs/page_window.go` (additions) | `windowLinks`, `windowLabel` (spec 11 §2.5) | 11 PR 1 only | 11 PR 2/4, any later page with a time pill |
| `static/sobs-ui.js`, `static/sobs-ui.css`, `templates/_ui_macros.html` | `window.SOBS.ui` (`svcIndex`, `svcColor`, `chart`, `zoomToWindow`, `panel`, `init`), `sobs-*` classes, `ui_assets`/`time_pill`/`query_bar`/`empty_state` (spec 11 §2) | 11 PR 1 only | 11 PR 2–4, 12, 13 PR 1, every feature page that lands after it |
| `static/sobs-span-detail.js` | one function: span-detail payload → DOM node (spec 08 §10) | 08 PR 2/PR 4 or 11 PR 3 | the other |

**Merge-conflict hotspots** (expect rebases, not design changes): `otlp_ingest.go` (02 A, 02 B,
09 PR 1, 09 PR 3), `kvquery.go` (05 PR 1, 06 PR 1, 06 PR 4, and 09 PR 2 if `matchKV` goes there), `server.go` route block and
`urlmap_native.go` (every new page), `templates/service.html` (03 PR 1, 07 PR 2, 10 PR 2/3),
`notif_check.go` (01 A/B/C), `templates/logs_explore.html` / `traces_explore.html` (05/06 feature
PRs vs 11 PR 2/3: land the feature PR first, the layout PR rebases), `templates/logs.html` /
`traces.html` (R3 vs R4).

## 4. Re-captures: exactly four, serialized

Each re-capture rewrites `go/testdata/golden.tar.gz`, so two open re-capture PRs always conflict.
Rule: **at most one re-capture PR open at a time**; the next one rebases and re-runs the capture
after the previous merges. Procedure and libchdb/`Dockerfile.capture` notes: spec 00 "Golden
corpus impact" and state doc §0.

| # | PR | Expected changed captures (the replay diff must match; anything else is an unintended edit) |
|---|---|---|
| R1 | spec 00 | `get__traces_help`, the X3 compile case, the `time_series_percentiles` compile/preview cases (spec 00 table) |
| R2 | spec 01 B (+ C if ready) | `get__settings_notifications`, `get__settings_help_notifications`, type-validation POST cases (spec 01 B.5); `/api/notifications/check` must not change |
| R3 | spec 03 §9 batch | every `get__traces*`, `get__` (summary), `get__api_ai_helper_actions_manifest`, linked `get__metrics*`, every `get__logs*` + `get__logs_help`, `get__settings`, every `get__errors*`; plus `get__settings_notifications` if 01 `query`/01 C join; plus `get__logs__logsview_sql_hastag` if L15 joins. The 4 `get__api_traces_span*` cases must **not** change |
| R4 | spec 12 PR 1 (+ spec 13 if ready) | **every captured HTML page** (`base.html` changes), and nothing else: no `/api/…` JSON, `/v1/…`, `/static/…` or `/mcp` case; `get__api_ai_helper_actions_manifest` must **not** change. Spec 12 §5 gives the stripped-body check that makes a 100 %-of-pages diff reviewable. With spec 13: its `/dashboards/…` cases |

**R3 and R4 are independent.** Either can go first; the second rebases and re-captures. R4 is
the only PR in this roadmap that edits `base.html`. Keep it that way: a `base.html` edit in any
other PR turns that PR into a full re-capture.

R3 contents (spec 03 §9 lists each item's details): 03 PR 2 links, 04 links, 05 PR 4, 06 PR 5,
07 PR 3, 08 PR 4, 09 PR 6, 10 PR 5, 01 `query` input, 01 C badges if not in R2, L15 optional.
An item whose target PR hasn't merged is **dropped** from the batch, not waited for; it goes in a
later batch. Prompt: the "PR 2" block in
[prompts/03_service_catalog_and_red.md](prompts/03_service_catalog_and_red.md).

## 5. What a user gets, per wave

| After | New surface (gap rows) |
|---|---|
| Wave 1 | Alerts fire on their own (A1); honest charts (X2, X3); faithful OTLP spans and metrics (T18, M1, M2, L14, L17); service catalog + service/endpoint pages with RED and Apdex (T1–T3); metrics catalog and gauge explorer (M5, M6); service map (T4); flame graph + span list + per-trace map (T10) |
| Wave 2 | Metric/log/APM monitors (A2, L11, T15); counter rates and histogram percentiles (M3, M4); trace explorer with `key:value` + facets (T5, T6 lists); span info (T11); deployment tracking (T13) |
| Wave 3–5 | Explorer group-by views (T6), log explorer + analytics + patterns + context link (L1–L5, L12), version compare, env scoping on new pages (T14), log pipelines, exclusion filters, log-based metrics (L8–L10), alert state (A3) |
| Wave 6 (R3) | All of the above linked from the existing captured pages; env scope on `/traces`, `/logs`, `/errors`; log monitors take a `key:value` query |
| UI track (spec 11) | Explorers with an always-visible query bar, facet rail, volume strip, one-line rows, a row side panel and add-as-column; one time pill and one colour per service on the new pages (05 UI rows #1–#5, #9–#11) |
| UI track (R4, specs 12–13) | New accent and density everywhere, grouped nav, quiet OK status and level stripes on `/logs` and `/traces`, uniform charts, Cmd/Ctrl+K palette; dashboard widget widths and variables (UI rows #6–#8, #12–#19, #21) |

## 6. Gap rows with no spec (deliberate)

| Row | Pri | Why not specced / where it goes |
|---|---|---|
| X5 schema upgrades | P1 enabler | Every spec was designed zero-DDL to avoid it (spec 01 C was amended in this pass from a new table to `sobs_app_settings` keys for that reason). Design `applySchemaUpgrades()` in the first spec that truly needs DDL (candidates: spec 02 D1 counter rollup, M8) |
| X1 OTLP/gRPC | P2 (decide) | Product decision: conflicts with the no-gRPC dependency stance (`go/go.mod`). Needs an owner's call, not a spec |
| L15 `has_tag()` never matches | P1 | One-line fix (`lower(hex(MD5(…)))`), changes a capture: optional R3 item (spec 03 §9) |
| L16 unbounded `analyze=1` | P2 | One-line bare `LIMIT 10000`, expected golden-neutral; wave-1 row above. The matrix row is the spec |
| M7 functions / timeshift | P2 | Sketched in spec 04 §10; 1 d/1 w timeshift needs > 48 h raw data (X5-style rollup) |
| M8 exemplars | P2 | `schema.sql` has no exemplar columns and `otlp_ingest.go` never reads OTLP exemplars, so it needs DDL (X5) plus an ingest change |
| A4 change monitor, A5 multi-alert, A7 mute/downtime | P2 | Small follow-ups on spec 01's evaluator once B lands |
| T16, T17, L13, M9, M10 | — | Won't do: SaaS cost controls or out-of-scope products (03 matrix) |
| UI: global server-side time window, live tail on the explorers, facet checkboxes (`kvRemove`), saved views, dashboard drag/resize grid | P2 | Deferred with reasons in spec 11 §7, spec 12 §3.3 and spec 13 §2 |
