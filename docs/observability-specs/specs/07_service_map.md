# Spec 07 — Service map and dependency tables

Covers gap row **T4** (service map / dependency graph incl. inferred DB/queue/HTTP/LLM nodes,
edge RED). Priority **P1**. Effort M. Also covers what spec 03 §1/§11 deferred here: the
dependency table on the service page and the per-dependency time share.

Requirements: `01_REQUIREMENTS.md` §A2. SOBS today: no
service map, no query joins parent and child spans across services (`02_SOBS_CURRENT_STATE.md`
§7, §8). `otel_traces` already stores everything needed: `TraceId`, `SpanId`, `ParentSpanId`
(lower-case hex for every OTLP encoding, `otlpHexID`, `otlp_ingest.go:28-41`), `ServiceName`,
`SpanAttributes` (merged resource + scope + span attrs).

## 0. Shape of the change

| PR | Content | Golden re-capture |
|---|---|---|
| **PR 1** | New route `/traces/map`: whole-system graph + edges table. One Go file, one template, tests | **None.** New sub-path of `/traces`, endpoint `view_traces` (same trick as spec 03 §2). `/traces/map` isn't in `go/testdata/manifest.json` (only `/traces`, `/traces/help`) |
| **PR 2** | `?service=` focus mode (1-hop graph + upstream/downstream tables + time share), `?caller=&callee=` edge page (per-resource breakdown, slowest/errors), `&resource=` resource-level map, and a "Dependencies" card on spec 03's service page | **None.** Spec 03's templates are new and uncaptured |
| **PR 3** (batched) | "Map" link on `/traces` and in spec 03 §9's batched nav/link PR | Yes, joins spec 03 §9 |

All zero-DDL. Reads `otel_traces` only.

**Works before T18.** Service→service edges come from parent/child ids, which need no
`SpanKind`. So the map is useful today. Only HTTP externals (§3.3) need T18 (spec 02 PR A),
because their attributes also appear on server spans.

## 1. Requirements §A2 `[must]` coverage

| Requirement (A2) | This spec | Notes |
|---|---|---|
| Upstream/downstream map from parent/child + peer attrs, edges with requests/errors/latency | ✅ PR 1 | Edge numbers defined in §3.2 |
| Inferred services (DB, queue, third-party HTTP) | ✅ PR 1 (DB, queue producer, LLM provider, `peer.service`), HTTP after T18 | Attribute mapping is a SOBS choice (§3.3) |
| Dependency table + side panel scoped to service→dependency, per-query breakdown for DBs | ✅ PR 2 (`?service=` tables, edge page) | Per-query = group by client `SpanName` + one sample statement. A10's "Queries tab" has no own matrix row; SQL formatting stays T11 / spec 08 |
| Resource-level dependency map | ✅ PR 2 (`&resource=`), approximate (§4.4) | |
| Per-trace "trace map" | ❌ → spec 08 | Trace detail is captured. Spec 08 reuses `peerKeyGo` (§3.3) |
| `[optional]` path focus, automatic cross-service issue detection | ❌ deferred | |
| `[optional]` (A1) "% time per dependency" | ✅ PR 2, simplified (§4.3) | |

## 2. Routes and UX

| URL | Mode |
|---|---|
| `/traces/map` | whole graph + edges table |
| `/traces/map?service=A` | A's 1-hop neighbourhood, upstream and downstream tables (PR 2) |
| `/traces/map?caller=A&callee=<node id>` | edge page (PR 2) |
| `…&resource=R` (with `service=A`) | resource-level map (PR 2) |

Common params: `range`/`from_ts`/`to_ts` via `pageWindow` (`page_window.go`, spec 03 §3.5 /
spec 04 §2.2; create or reuse; 7-day cap). Template `templates/service_map.html`, rendered with
`s.renderPageReq(w, r, "service_map.html", "view_traces", ctx)`. Register
`endpointPaths["view_service_map"] = "/traces/map"` in `urlmap_native.go` (create or reuse from
spec 03). Non-GET/HEAD → 405 with `Allow: GET, HEAD`. Never 500 on a chDB error: render
`error_msg`.

**Graph.** The bundled `static/echarts.min.js` is ECharts 6.0.0 full build (graph series and
force layout present). One `graph` series, `layout: 'force'`, `roam: true`,
`edgeSymbol: ['none','arrow']`. Node size ∝ log(calls in), edge width ∝ log(calls), edge and
node colour by error % (theme-aware, as in `metrics_anomaly.html`). Inferred nodes get a
different symbol and a type label (`db`, `queue`, `llm`, `http`, `peer`, `unknown`).
Click a node → `?service=`; click an edge → edge page. In PR 1 (before those modes exist) a
node links to `/traces/services?service=` if spec 03 has landed, else `/traces?service=`, and
edges aren't clickable. **URLs are precomputed in Go** and sent
in the `tojson` payload (JS can't call `url_for`). ponytail: force layout; a layered
left-to-right layout in Go only if users find force graphs unreadable.

**Edges table** (the tested deliverable; the graph renders the same JSON): caller, callee
(type badge), calls (≈ when sampled), calls/s, error %, p50/p95/p99 ms. Sort allowlist
`sort ∈ {calls, error_rate, p95, p99}`, default calls desc. Top **300** edges by calls feed
both table and graph. When more exist, say so. A line above the table states the sample rate
when `keep < 10000` (§4.1).

## 3. Definitions

### 3.1 Service edge

A span `c` with `ParentSpanId != ''` whose parent `p` (same `TraceId`, `p.SpanId =
c.ParentSpanId`) has `p.ServiceName != c.ServiceName` is one call **caller = p.ServiceName →
callee = c.ServiceName**. Same-service pairs are not edges. A child whose parent isn't found
gives caller `(unknown)`: the caller doesn't send spans to SOBS, the parent is older than the
pad, or trace context came from outside (browser, proxy). This is a useful signal, so show it
as an `unknown` node.

### 3.2 Edge numbers

- **Service edges: callee side.** Calls, errors (`c.StatusCode = 'STATUS_CODE_ERROR'`) and
  latency (`c.Duration`) come from the child span, which is the callee's entry span. It doesn't
  include network time.
- **Inferred edges: caller side.** The client span itself is the only side.
- Counts are per child span timestamp in `[from, to)`.

### 3.3 Inferred nodes (SOBS mapping)

A span with `SpanKind NOT IN ('SERVER','CONSUMER')` and **no child span in the sample** (§4.2)
gets a peer key. The first rule that matches wins. Attribute names are OTel semconv (old/new
pairs) as SOBS reads them. **Verify each name against the semconv version in use before
coding.** Don't trust this list blindly.

| # | Node id | Rule |
|---|---|---|
| 1 | `peer:<v>` (merged into `svc:<v>` in Go when `<v>` is a known service) | `peer.service` |
| 2 | `db:<system>[/<namespace>]` | `db.system.name` or `db.system`; namespace `db.namespace` or `db.name` |
| 3 | `queue:<system>/<destination>` | `messaging.system` **and** producer: `SpanKind = 'PRODUCER'` or `messaging.operation.type`/`messaging.operation` ∈ (`publish`,`send`,`create`); destination `messaging.destination.name` or `messaging.destination` |
| 4 | `llm:<provider>` | `gen_ai.provider.name` or `gen_ai.system` (same pair `otlp_ingest.go:366-369` and `handlers_pages.go:1457` read). Root `/v1/ai` CLIENT spans (`handlers_v1_ingest.go:179,210`) land here |
| 5 | `http:<host>` | **only `SpanKind IN ('CLIENT','PRODUCER')`** (needs T18): `server.address`, else `net.peer.name`, else `domain(url.full)`, else `domain(http.url)` |

Rule 5 needs kind because semconv puts `server.address` on HTTP **server** spans too. Without
the kind check every leaf server span becomes an "external call". Consumer-side queue edges
(queue → service) are skipped: an instrumented consumer whose span is a child of the producer
already gives a service edge, and span links aren't stored before T18.

**One rule table, two evaluators.** Define the rules once in Go (`peerRules`) and generate both
`peerKeySQL()` (a `multiIf` over `SpanAttributes[...]`) and `peerKeyGo(attrs, kind)` from it.
Spec 08's per-trace map uses `peerKeyGo`. The chdb test asserts they agree on the fixture.
The generated SQL contains only fixed, balanced, `?`-free literals. Test
`strings.Count(sql, "?") == len(args)` (spec 05's `inlineParams` lesson).

## 4. SQL

Rules: `?` params for every user value. No alias equal to an `otel_traces` column (spec 03
§4). `<W>` = exact window on `Timestamp`. `<Wp>` = `[from − 5 min, to + 5 min)` (parents start
earlier; 5 min also absorbs clock skew). `<S>` = `cityHash64(TraceId) % 10000 < ?`. **None of
this SQL is verified against chDB.** It must run in the chdb test (§6) before review.

### 4.1 Memory: sample whole traces

This is the first self-join on `otel_traces`. chDB runs with `max_server_memory_usage` 768 MB by
default (`chdbConnectTarget`, `go/internal/store/chdb.go:77-81`), and no SOBS query sets
per-query settings yet. A hash join keeps its right side in memory, so:

1. **Pre-count:** `SELECT count() FROM otel_traces WHERE <Wp>` → `n` (reads `Timestamp` only).
2. `keep = clamp(ceil(10000 · budget / n), 1, 10000)` with `budget = 300000` spans. ponytail:
   constant; make it a setting only if someone hits it.
3. Every query below uses `<S>` on **both** sides. Sampling by `TraceId` hash keeps whole
   traces, so edges stay consistent. Counts are scaled by `10000 / keep` and shown with `≈`.
   Error % and quantiles need no scaling.
4. Every join query ends with `SETTINGS max_rows_in_join = 1200000` (4 × budget, numeric, no
   quotes). If the estimate is off, the query throws and the page shows "window too large,
   narrow it" instead of pushing the whole process over its memory cap. The chdb test checks
   that chDB enforces this setting (§6).
5. **Build side must be small.** ClickHouse builds the right side of the join. Keep the right
   side to `TraceId, SpanId, ServiceName` (renamed in the subquery). Keep Q1's orientation
   (children left, parents right) in every mode, because swapping it loses orphans and lets `ANY`
   collapse siblings. Shrink the right side with filters instead (§4.3).

### 4.2 Queries

```sql
-- Q1 service edges (+ orphans). ANY: a re-exported duplicate parent must not fan out.
SELECT p.psvc AS caller, c.csvc AS callee,
       count() AS calls,
       countIf(c.cerr) AS errors,
       quantiles(0.5, 0.95, 0.99)(c.cdur) AS lat_ns
  FROM (SELECT TraceId AS tid, ParentSpanId AS psid, ServiceName AS csvc,
               Duration AS cdur, StatusCode = 'STATUS_CODE_ERROR' AS cerr
          FROM otel_traces
         WHERE <W> AND <S> AND ParentSpanId != '') AS c
  ANY LEFT JOIN
       (SELECT TraceId AS tid, SpanId AS sid, ServiceName AS psvc
          FROM otel_traces
         WHERE <Wp> AND <S>) AS p
    ON c.tid = p.tid AND c.psid = p.sid
 WHERE p.psvc != c.csvc            -- unmatched parent: psvc = '' → caller (unknown)
 GROUP BY caller, callee
 ORDER BY calls DESC
 LIMIT 301
SETTINGS max_rows_in_join = 1200000

-- Q2 inferred edges: leaf client spans with a peer key
SELECT s.svc AS caller, s.peer AS callee,
       count() AS calls, countIf(s.err) AS errors,
       quantiles(0.5, 0.95, 0.99)(s.dur) AS lat_ns
  FROM (SELECT TraceId AS tid, SpanId AS sid, ServiceName AS svc, Duration AS dur,
               StatusCode = 'STATUS_CODE_ERROR' AS err, <peerKeySQL> AS peer
          FROM otel_traces
         WHERE <W> AND <S> AND SpanKind NOT IN ('SERVER','CONSUMER') AND peer != '') AS s
  LEFT ANTI JOIN
       (SELECT TraceId AS tid, ParentSpanId AS psid
          FROM otel_traces
         WHERE <Wp> AND <S> AND ParentSpanId != '') AS k
    ON s.tid = k.tid AND s.sid = k.psid
 GROUP BY caller, callee
 ORDER BY calls DESC
 LIMIT 301
SETTINGS max_rows_in_join = 1200000
```

- Q1's `WHERE p.psvc != c.csvc` depends on unmatched rows getting `''` (`join_use_nulls = 0`,
  the default). The chdb test pins it with an orphan vector. If chDB returns NULL instead,
  switch to `ifNull`.
- Q2's "no child at all" is stricter than "no cross-service child": a client span that has a
  same-service child (e.g. a connect sub-span) gives no inferred node. ponytail: accepted; a
  cross-service-only anti-join needs the parent's service on the build side.
- Merge Q1 + Q2 in Go, sort, keep the top 300. Node list = endpoints of the kept edges.

### 4.3 `?service=A` (PR 2)

- Upstream: Q1 unchanged in orientation, with `ServiceName = ?` (A) in the child subquery and
  the parent subquery shrunk by `(TraceId, SpanId) IN (SELECT TraceId, ParentSpanId FROM
  otel_traces WHERE ServiceName = ? AND <W> AND <S> AND ParentSpanId != '')`. Unverified like
  the rest. Don't swap sides: with A's children as the build side, orphans into A vanish and
  `ANY` collapses two A-children of one parent into one call.
- Downstream: Q1 with `ServiceName = ?` in the parent subquery (already the right side), plus
  Q2 with `ServiceName = ?` in `s`.
- **Time share** (simplified [optional] A1): for each downstream edge, `Σ callee duration (or client
  span duration for inferred) / Σ A entry-span duration` in the window, from spec 03's tiles
  query (`sum(Duration)` added). Label it "time in calls, % of A's request time". Concurrent
  calls can push it past 100 %. Say so in the column help rather than clamping.

### 4.4 Edge page and resource map (PR 2)

- **Edge page** `caller=A&callee=svc:B`: Q1 restricted to `p.psvc = ? AND c.csvc = ?`, grouped by
  callee `SpanName`, plus slowest 10 and latest 10 error child spans with links to
  `url_for('view_traces', trace_id=…)`. For `callee=db:…|queue:…|llm:…|http:…|peer:…`: Q2
  restricted to `svc = ? AND peer = ?`, grouped by client `SpanName`, with one sample of
  `db.query.text`/`db.statement` (`any(...)`, cut to 300 chars with `substringUTF8`). For
  `caller=(unknown)`: orphan child spans of B grouped by `SpanName`.
- **Resource map** `service=A&resource=R`: add `tid IN (SELECT TraceId FROM otel_traces WHERE
  ServiceName = ? AND SpanName = ? AND <E> AND <W> AND <S>)` to both sides (`<E>` =
  `entrySpanPredicate`, spec 03 §3.1). **Approximate:** it shows every edge in traces that
  contain R, so a trace that hits A twice with different resources mixes them. Label it "calls in
  traces that include A · R".

## 5. Go code

| File | Content |
|---|---|
| `go/cmd/sobs/handlers_service_map.go` (new) | `handleViewServiceMap` (mode switch), one builder per query returning `(sql, params)`, `sampleKeep(n, budget)`, `mergeEdges` (Q1+Q2, `peer:` → `svc:` merge, top-N, scaling), `graphPayload` (nodes, edges, precomputed URLs) |
| `go/cmd/sobs/peer_rules.go` (new, or reuse if spec 08 PR 1 created it) | `peerRules` + `peerKeySQL` + `peerKeyGo`, the single home shared with spec 08's per-trace map |
| `go/cmd/sobs/urlmap_native.go` | add `view_service_map` |
| `go/cmd/sobs/server.go` | `s.route("/traces/map", s.handleViewServiceMap)` next to `/traces` |
| `templates/service_map.html` (new) | `extends "base.html"`; same Jinja subset and ECharts pattern as spec 03 §6 |

Don't add the template to `aiActionPageTemplates` (captured AI action manifest) until PR 3.

## 6. Tests

1. **Pure Go:** `sampleKeep` (n = 0, n ≤ budget → 10000, huge n → 1), count scaling,
   `peerKeyGo` table test over each rule plus precedence plus the SERVER/CONSUMER exclusion and
   rule 5 needing CLIENT/PRODUCER, `peer:` → `svc:` merge, `mergeEdges` top-N and ordering,
   `graphPayload` URLs, `?`-count check on every builder.
2. **FakeDB handler tests** rendering the real template with non-empty edges, empty window,
   query error → `error_msg`, POST → 405, and user values never inside SQL text.
3. **chdb test** (`//go:build chdb`, `go/cmd/sobs/service_map_chdb_test.go`) plus a
   **`Dockerfile.ci` line** (CI runs chdb tests only for `./goldenreplay/...` otherwise). Fixture,
   `keep = 10000`:
   - A root span → A client span (`SpanKind='CLIENT'`, `server.address=b`) → B span whose parent is A's client span. Expect edge A→B = 1 and **no** `http:b` node, because the client span has a child.
   - A's client span (the parent of B's span) inserted twice (duplicate export). Expect A→B still = 1 (`ANY` protects only against duplicated parents; a duplicated child would count 2).
   - B leaf span with `db.system=postgresql`, `db.name=orders`. Expect B→`db:postgresql/orders` = 1.
   - Same-service child (B→B). Expect no edge.
   - Orphan: C span with `ParentSpanId` of a missing span. Expect `(unknown)`→C = 1.
   - Parent 3 minutes before `from`, child inside the window. Expect the edge to be found (pad).
   - Root `/v1/ai`-style CLIENT span with `gen_ai.provider.name=openai`. Expect `llm:openai`.
   - Leaf INTERNAL span with `server.address=x` (no kind). Expect **no** `http:x` node.
   - Agreement: for every fixture span, `peerKeySQL` result == `peerKeyGo` result.
   - `max_rows_in_join`: run Q1 with a test-only guard of 2 rows and assert an error (proves chDB
     enforces it). Then sampling: with `keep = 5000`, every edge's rows come from whole traces.

Coverage floor 85.0 %: tests 1 + 2 must cover the new file without the chdb test.

## 7. Acceptance criteria

- `/traces/map` shows a graph and an edges table for the window, with services, `(unknown)` and
  inferred DB/queue/LLM nodes, before T18. HTTP externals appear once T18 lands.
- Edge numbers follow §3.2. `≈` and the sample rate are shown when sampled.
- A 7-day window on a large store either renders sampled or shows the "window too large" error.
  It never takes the process down.
- PR 2: focus mode, edge page and resource map work, and the service page's Dependencies card
  links in.
- No captured byte changes: the replay passes without re-capture, and
  `git diff --stat main -- templates/` lists only new files.
- Unit, FakeDB and chdb tests pass, the chdb test runs in CI, and coverage is ≥ 85.0 %.

## 8. Deferred

| Item | Where / when |
|---|---|
| Per-trace map, % exec time per node | spec 08 PR 1 (Map tab on the new, uncaptured `/traces/view`), reusing `peer_rules.go` |
| Queue consumer edges via span links | after T18 stores `Links` |
| Cross-service-only anti-join for inferred nodes | if same-service client sub-spans hide real externals |
| Layered layout, path focus | if asked |
| Env filter | spec 10 PR 2: `env`/`version` scope on the child (left) side of the join only, so callers from another env still show |
| Pre-aggregated edge MV | only if sampled scans are too slow; needs DDL (gap X5) |
