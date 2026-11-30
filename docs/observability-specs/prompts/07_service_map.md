# Prompt 07 — Service map and dependency tables

Two PRs, one prompt each. Copy the **Common** block plus **exactly one** PR block into a fresh
coding-agent session at the repo root. Order: PR 1, then PR 2. The "Map" link from captured
pages (spec PR 3) is **not** part of these. It goes into the batched re-capture PR in spec 03 §9.

---

## Common (copy with every PR block)

You are implementing part of `docs/observability-specs/specs/07_service_map.md` in the SOBS repo (Go
server in `go/cmd/sobs`, embedded chDB, Jinja-subset templates in repo-root `templates/`). Read
the spec first. It is the source of truth. This prompt only adds how to work.

**Hard constraints (read before editing):**
- **Golden corpus.** `go/goldenreplay` byte-diffs every captured route against
  `go/testdata/golden.tar.gz`. Change no captured byte:
  - Don't edit any existing captured template (`base.html`, `traces.html`, `traces_help.html`).
    PR 1 adds only `service_map.html`. PR 2 may also edit spec 03's uncaptured `service.html`.
    Check with `git diff --stat main -- templates/`.
  - Don't change `handleViewTraces`, the trace-detail code, existing SQL, views or `schema.sql`.
  - Don't add the page to `aiActionPageTemplates` (`ai_helper_context.go`). The AI action
    manifest is captured.
  - The Traces nav item is highlighted without editing `base.html`: the route is under
    `/traces/` and the handler passes endpoint `"view_traces"` to `renderPageReq`. Comment this.
- **No DDL.** `ensureSchema` never upgrades existing stores. Read `otel_traces` only.
- **Memory.** This is the first self-join on `otel_traces`, and chDB's whole-process cap is
  768 MB by default (`chdbConnectTarget`). Implement spec §4.1 exactly: pre-count, whole-trace
  hash sampling on **both** join sides, the minimal right (build) side, `ANY` strictness,
  `SETTINGS max_rows_in_join`. The build (right) side must be small: keep Q1's orientation
  (children left, parents right) in every mode and shrink the right side with filters (spec
  §4.3). Never ship a join without the guard.
- **SQL safety.** Every user value (service, callee id, resource, bounds, `keep`) is a `?` arg.
  Sort expressions come from Go allowlists. Generated SQL holds only fixed, balanced, `?`-free
  literals, because `inlineParams` (`go/internal/store/params.go`) skips `?` inside quotes.
  Assert `strings.Count(sql, "?") == len(args)` for every builder. No alias may equal an
  `otel_traces` column name. The spec's SQL is **unexecuted**: the chdb test decides, and you
  fix the SQL where it disagrees (e.g. NULL vs `''` for unmatched `LEFT JOIN` rows).
- **Peer rules.** Build `peerKeySQL` and `peerKeyGo` from one Go rule table (spec §3.3) in
  `go/cmd/sobs/peer_rules.go`, the single home spec 08 shares (reuse it if spec 08 PR 1 already
  created it). Before
  coding, check each attribute name against the OTel semantic-conventions docs; the spec marks
  the list unverified. Keep rule 5 (HTTP host) gated on `SpanKind IN ('CLIENT','PRODUCER')`.
- **`url_for`.** Don't edit `urlmap_gen.go`. Add `view_service_map` in
  `go/cmd/sobs/urlmap_native.go`'s `init()` (create the file if spec 03 hasn't).
- **Method guard.** `/traces/map` isn't in `rawRouteAllow`. Return 405 with `Allow: GET, HEAD`
  for other methods.
- **Reuse, don't duplicate:** `entrySpanPredicate` (`apm_sql.go`), `pageWindow`
  (`page_window.go`), `timeWindowConditions`, `normalizeChTimestampTime`, `renderPageReq`. Find
  each with `grep -rn "func <name>\|const <name>" go/cmd/sobs`. If missing, create it as spec 03
  §3.1/§3.5 defines it.
- **Templates.** Only constructs already in `templates/traces.html` or
  `templates/metrics_anomaly.html`. ECharts `graph` series from `static/echarts.min.js` with
  `| tojson`, theme detection as in `metrics_anomaly.html`. Click targets are URLs precomputed
  in Go. No new JS files, CSS frameworks or Go modules.
- **Errors never 500.** chDB errors, including the join guard, render the page with
  `error_msg` ("window too large, narrow it" for the guard).
- **Coverage floor** `go/COVERAGE_FLOOR` (85.0 %): unit and FakeDB tests alone must cover the
  new code. The chdb test is extra and needs its own `Dockerfile.ci` line, because CI runs chdb
  tests only for `./goldenreplay/...`.

**Verification (every PR), from `go/`:**
- `gofmt -l ./cmd/sobs` prints nothing; `go vet ./... && go test ./...` passes
- with libchdb: `CHDB_LIB_PATH=… go test -tags chdb -run ServiceMap ./cmd/sobs/`
- replay must pass **without** re-capture:
  `CHDB_LIB_PATH=… go test -tags chdb -run TestGoldenCorpus ./goldenreplay/...`
- the coverage gate as in `CONTRIBUTING.md` "Coverage floor"

**No local libchdb?** (Linux `.so`, see `go/CHDB_PIN.md`.) Do everything else and run plain
`go test`. Then run the chdb test and replay in the local-only `Dockerfile.capture` image or in
CI. If you can't, say so in the PR description and leave the PR as a draft.

**PR description lists:** new files, replay result (no re-capture), test commands with
results, which shared helpers were reused or created, whether T18 has landed (check
`ingestOTLPTraces` for the OTLP `kind` field; HTTP externals stay empty until it has), and
screenshots (light, dark, narrow viewport).

---

## PR 1 — `/traces/map` (whole graph + edges table)

**Goal:** spec §2 (whole-graph mode), §3, §4.1, §4.2, §5, §6.

**Steps:**
1. Read spec §3–§4. Then read `handleViewTraces`, `templates/traces.html` (window picker,
   page header macro) and `templates/metrics_anomaly.html` (ECharts block) as patterns.
2. TDD the pure helpers first: `sampleKeep`, count scaling, `peerRules` → `peerKeyGo` (table
   test per rule, precedence, SERVER/CONSUMER exclusion, rule 5 kind gate), `mergeEdges` (Q1 +
   Q2, `peer:` → `svc:` merge when the name is a known service, top 300, `(unknown)` caller),
   `graphPayload` (nodes, edges, precomputed URLs).
3. One builder per query (pre-count, Q1, Q2) returning `(sql, params)`, plus `peerKeySQL`.
   FakeDB tests assert SQL text, args, the `?` count, and that user values never appear in the
   SQL.
4. `handleViewServiceMap`, the route line next to `s.route("/traces", …)` in `server.go`,
   `urlmap_native.go`, and `templates/service_map.html` (graph above, edges table below, sample
   rate line, `≈` on scaled counts). Handler tests render the real template with non-empty
   edges, an empty window, a query error and POST → 405.
5. `//go:build chdb` test `go/cmd/sobs/service_map_chdb_test.go`: temp store as in
   `go/internal/store/insert_roundtrip_test.go`, apply `schemaSQL` via `splitSQLStatements`,
   insert spec §6.3's fixture, assert every listed vector (including the guard-throws and
   `peerKeySQL` == `peerKeyGo` checks). Add the `Dockerfile.ci` line.
6. Manual check: run the server, send OTLP/JSON to `/v1/traces` with two services in one trace
   (root in A, child in B with `parentSpanId` = A's span) and a B leaf span with `db.system`.
   Open `/traces/map` and confirm the A→B and B→db edges, then click a node and an edge (PR 1:
   the node link goes to `/traces/services?service=` if spec 03 has landed, else
   `/traces?service=`).

## PR 2 — focus mode, edge page, resource map, Dependencies card

**Precondition:** PR 1 merged. Spec 03 PR 1 merged for the Dependencies card and time share. If
it hasn't, skip those two items and say so in the PR description.

**Goal:** spec §2 (other modes), §4.3, §4.4.

**Steps:**
1. `?service=A`: upstream = Q1 with A in the child subquery and the parent side shrunk by the
   `(TraceId, SpanId) IN (…)` filter from spec §4.3 (don't swap join sides); downstream = Q1
   with A in the parent subquery plus Q2 filtered to A. The graph shows A and its 1-hop neighbours, plus
   upstream and downstream tables. Add the time-share column from spec 03's tiles query
   (`sum(Duration)` of A's entry spans) with the "can exceed 100 %" help text.
2. Edge page `caller=&callee=`: three variants (service callee, inferred callee, `(unknown)`
   caller). Each has a per-`SpanName` table plus slowest 10 and latest 10 errors with trace
   links. DB edges show one `substringUTF8`-cut sample statement.
3. `&resource=R` with `service=A`: the `TraceId IN (…)` restriction on both sides, labelled as
   approximate (spec §4.4).
4. Dependencies card on spec 03's `service.html`: top 5 upstream and top 5 downstream edges with
   a link to `/traces/map?service=A`. This template is uncaptured, so editing it is free. Verify
   with `git diff --stat main -- templates/` that it is the only existing template touched.
5. Extend the chdb test: upstream/downstream for B in the fixture, edge page counts, the
   resource restriction (a trace without R contributes nothing), one parent with two children in
   A counting 2 upstream, and an orphan into A giving `(unknown)`→A = 1.
