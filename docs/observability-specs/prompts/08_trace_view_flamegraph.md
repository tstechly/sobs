# Prompt 08 — Trace view: flame graph, span list, per-trace map, span info

Three PRs, one prompt each. Copy the **Common** block plus **exactly one** PR block into a fresh
coding-agent session at the repo root. Order: PR 1, then PR 2 and PR 3 in either order. The
links from captured pages and the waterfall's `detail=1` panel (spec PR 4) are **not** part of
these. They go into the batched re-capture PR in spec 03 §9.

---

## Common (copy with every PR block)

You are implementing part of `docs/observability-specs/specs/08_trace_view_flamegraph.md` in the SOBS
repo (Go server in `go/cmd/sobs`, embedded chDB, Jinja-subset templates in repo-root
`templates/`). Read the spec first. It is the source of truth. This prompt only adds how to
work.

**Hard constraints (read before editing):**
- **Golden corpus.** `go/goldenreplay` byte-diffs every captured route against
  `go/testdata/golden.tar.gz`. Change no captured byte:
  - Don't edit any existing template (`base.html`, `traces.html`, `traces_help.html`). PR 1 adds
    only `templates/trace_view.html`; PR 2 may add `static/sobs-span-detail.js`. Check with
    `git diff --stat main -- templates/ static/`.
  - Don't modify `buildTraceDetail`, `buildSpanTree`, `handleViewTraces` or
    `handlers_pages_traces_detail.go` at all. Call `buildSpanTree`; copy the one-line log-count
    SQL instead of refactoring it out.
  - Don't add the page to `aiActionPageTemplates` (`ai_helper_context.go`). The AI action
    manifest is captured.
  - The Traces nav item is highlighted without editing `base.html`: the route is under
    `/traces/` and the handler passes endpoint `"view_traces"` to `renderPageReq`. Comment this.
- **No DDL.** `ensureSchema` never upgrades existing stores. Read `otel_traces`/`otel_logs` only.
- **Numbers.** Exec time and flame rows are computed in integer ns from
  `toUnixTimestamp64Nano(Timestamp)` and raw `Duration`, both read with `spanInt64` (they arrive
  as JSON strings; FakeDB fixtures must give strings too). The payload sends **offsets from the
  trace start**, never absolute epoch ns (above 2^53). Exec time is a SOBS definition (spec §4);
  label it so in the UI help text.
- **Dedupe, then tree.** Dedupe rows by `SpanId` (first wins), blank self-parents, then call
  `buildSpanTree` and build **every** number from its output. Spans in parent cycles are dropped
  by the tree walk; count them in a note, nowhere else.
- **SQL safety.** Every user value (`trace_id`, span id, `q`) is a `?` arg. Generated SQL holds
  only fixed, balanced, `?`-free literals, because `inlineParams`
  (`go/internal/store/params.go`) skips `?` inside quotes. Assert
  `strings.Count(sql, "?") == len(args)` for every builder. No alias may equal an `otel_traces`
  column name. The spec's SQL is **unexecuted**: the chdb test decides.
- **Peer rules live in `go/cmd/sobs/peer_rules.go`** (`peerRules`, `peerKeySQL`, `peerKeyGo`).
  If spec 07 PR 1 already created it, import it. If not, create it from spec 07 §3.3 (check the
  attribute names against the OTel semantic conventions first; keep the HTTP rule gated on
  `SpanKind IN ('CLIENT','PRODUCER')`). Never define the rules anywhere else.
- **`url_for`.** Don't edit `urlmap_gen.go`. Add `view_trace_view` in
  `go/cmd/sobs/urlmap_native.go`'s `init()` (create the file if spec 03 hasn't).
- **Method guard.** `/traces/view` isn't in `rawRouteAllow`. Return 405 with `Allow: GET, HEAD`
  for other methods.
- **Templates.** Only constructs already in `templates/traces.html` or
  `templates/metrics_anomaly.html`. ECharts from `static/echarts.min.js` (6.0.0 full build) with
  `{{ payload | tojson }}` (HTML-safe) and theme detection as in `metrics_anomaly.html`. All URLs
  precomputed in Go. Escape every string you insert from fetched JSON (copy `_escHtml` from
  `traces.html:1035`). No CSS frameworks or Go modules.
- **Errors never 500.** chDB errors render the page with `error_msg`; a missing trace renders
  "Trace not found" with HTTP 200.
- **Coverage floor** `go/COVERAGE_FLOOR` (85.0 %): unit and FakeDB tests alone must cover the
  new code. The chdb test is extra and needs its own `Dockerfile.ci` line, because CI runs chdb
  tests only for `./goldenreplay/...`.

**Verification (every PR), from `go/`:**
- `gofmt -l ./cmd/sobs` prints nothing; `go vet ./... && go test ./...` passes
- with libchdb: `CHDB_LIB_PATH=… go test -tags chdb -run TraceView ./cmd/sobs/`
- replay must pass **without** re-capture:
  `CHDB_LIB_PATH=… go test -tags chdb -run TestGoldenCorpus ./goldenreplay/...`
- the coverage gate as in `CONTRIBUTING.md` "Coverage floor"

**No local libchdb?** (Linux `.so`, see `go/CHDB_PIN.md`.) Do everything else and run plain
`go test`. Then run the chdb test and replay in the local-only `Dockerfile.capture` image or in
CI. If you can't, say so in the PR description and leave the PR as a draft.

**PR description lists:** new files, replay result (no re-capture), test commands with
results, shared helpers reused or created (`peer_rules.go`, `urlmap_native.go`), whether T18 has
landed (check `ingestOTLPTraces` for the OTLP `kind` field and `Events` writes), and screenshots
of each tab (light, dark, narrow viewport) for a trace with 3+ services and an error.

---

## PR 1 — `/traces/view` (header, Flame graph, Span list, Map)

**Goal:** spec §2–§7, §11, §12 items 1, 2 and 4.

**Steps:**
1. Read spec §3–§7. Then read `buildTraceDetail` and `buildSpanTree`
   (`handlers_pages_traces_detail.go`), the waterfall and raw-span panel JS in
   `templates/traces.html` (`:583-660`, `:928-1042`) and `templates/metrics_anomaly.html`
   (ECharts block) as patterns.
2. TDD the pure helpers first, with the spec tables as test vectors: dedupe + self-parent
   blanking + cycle note, `selfTimes` (§4, all 8 rows), `flameRows` (§5.1, all 5 rows),
   `serviceBreakdown` (sums to 100 ± 0.01), `spanListRows`, `traceMap` (service edges,
   `(unknown)` caller, inferred attribution, `peer:` → `svc:` merge, entry-span error border, red
   exit edge, inferred nodes suppressed when truncated). Add a payload test that no number
   exceeds 2^53.
3. `traceViewSpansSQL()` (Q1, spec §3.1) and the count query used only when Q1 returns 5001
   rows. FakeDB tests assert SQL text, args, the `?` count, that the count query runs only on
   truncation, and that `trace_id` never appears in SQL text.
4. `handleViewTraceView`, the route line next to `s.route("/traces", …)` in `server.go`,
   `urlmap_native.go`, and `templates/trace_view.html`: header with the service breakdown bar,
   tabs (`tab` param picks the initial one), flame graph per spec §5.2 (data item
   `[startMs, endMs, row, spanIndex]` with `encode: {x: [0, 1], y: 2}` so `weakFilter` keeps
   edge-crossing spans), colour select, Errors checkbox, side panel loading the **existing**
   raw-span API (no `detail` yet), span list with client-side sort, Map with ECharts `graph`.
   Handler tests render the real template for a populated trace, an empty `trace_id`, not found,
   a query error, and POST → 405.
5. `//go:build chdb` test `go/cmd/sobs/trace_view_chdb_test.go`: temp store as in
   `go/internal/store/insert_roundtrip_test.go`, apply `schemaSQL` via `splitSQLStatements`,
   insert a 3-service trace (rows directly if T18 hasn't landed), assert `start_ns` is exact to
   the ns and Q1's order. Add the `Dockerfile.ci` line.
6. Manual check: send OTLP/JSON to `/v1/traces` with a root in A, a child in B, two overlapping
   B children, a B leaf with `db.system`, and one ERROR span. Open `/traces/view?trace_id=…`:
   overlapping children sit on different rows, wheel-zoom and drag work, the Errors checkbox
   dims the rest, the span list percentages sum to 100, the Map shows A→B and B→db with the
   error border, and clicking a span opens the raw JSON.

## PR 2 — span detail (`detail=1`): events, links, error, SQL

**Precondition:** PR 1 merged. Events/links show only after spec 02 PR A (T18); error summary
and SQL work without it. Say which case applies in the PR description.

**Goal:** spec §8, §12 items 2 (PR 2 part) and 3 (detail query).

**Constraints specific to this PR:**
- The non-detail path of `handleApiRawSpan` must be **untouched**: same SELECT text, same
  payload, no moved lines. Add one `if r.URL.Query().Get("detail") == "1"` branch that calls a
  new `s.rawSpanDetail(...)` and runs a **second** query. The 4 captured raw-span cases don't
  send `detail`, so replay must stay green.
- **Masking.** `maskPayloadJSON` descends only into `*jsonenc.Object` and `[]any`; anything else
  that isn't a plain scalar (Go maps, typed slices, `chDateTime`) becomes the mask string. Build
  ordered objects and `[]any` lists, format event `ts` as a string, mask the `detail` object,
  and only then derive `error` and `sql` from masked values. Re-mask
  `buildPayload(spanAttrs, resourceAttrs)` inside the branch to get the untruncated masked
  attributes; don't reuse the handler's `maskedPayload`, which may be truncated.
- **`formatSQL`** per spec §8: one scan tracking quotes, comments and paren depth; longest
  keyword match first (`DELETE FROM`, `LEFT JOIN`); no newline at offset 0; keep the newline
  ending a `--` comment. All spec vectors pass, plus `testing.F` seeds for the invariant
  "whitespace-stripped input == whitespace-stripped output".

**Steps:**
1. TDD `formatSQL` with the spec table and fuzz seeds.
2. TDD the error-summary precedence (event → attribute → `StatusMessage` → `error.message`) and
   `demangleStack` on the result.
3. `rawSpanDetail`: the §8 query, events/links (caps 32, 8 KB strings, 32 KB stacks,
   `_truncated` flags), masking order, `error`, `sql`, `sql_formatted`, `db_system`. FakeDB tests
   with masking **on**: events, `ts` and flags survive; a `password` event attribute and a mask
   pattern inside a stack are masked; `sql` comes from the masked value; without `detail` the SQL
   list and payload are byte-identical to before.
4. Panel rendering in `trace_view.html` (or `static/sobs-span-detail.js`, which PR 4 will also
   load from `traces.html`): Error block with copy button, SQL `<pre>`, Events table, Links with
   URLs to `/traces/view`, then the raw JSON. Hidden when empty.
5. Extend the chdb test (after T18): ingest a span with an `exception` event and a link through
   `ingestOTLPTraces`; assert the detail query returns `exception.stacktrace` and the link span
   id. If `Events.Attributes` doesn't decode as the spec's SELECT assumes, fix the SELECT (spec 02
   §A3 decides the insert shape) and note it in the PR.

## PR 3 — in-trace search

**Precondition:** PR 1 and spec 05 PR 1 (`compileKV`, `traceKVProfile` in `kvquery.go`) merged.
If spec 05 PR 1 hasn't landed, stop and say so.

**Goal:** spec §9, §12 item 2 (PR 3 part).

**Steps:**
1. `traceViewKVProfile`: a copy of `traceKVProfile` whose `FreeText` is a **fresh slice** with
   `ServiceName` added. Add a test that `traceKVProfile.FreeText` is unchanged afterwards.
2. `traceSearchSQL(traceID, q)`: blank `q` or empty compiled SQL → no query. Otherwise
   `SELECT DISTINCT SpanId FROM otel_traces WHERE TraceId = ? AND (<compiled>) LIMIT ?` with the
   `?`-count assertion. A compile error goes under the input; the page still renders.
3. Template: GET form in the header keeping `trace_id` and `tab`; matches at full opacity, the
   rest at 0.25 (AND with the Errors checkbox); "k of N" with ◀ ▶ stepping through matches in
   start order and zooming to each; the "M beyond the first 5000 spans" note. The span list tab
   is not filtered.
4. Extend the chdb test: `service:B`, free text matching a service name, and
   `@http.status_code:>=500` return the expected span ids for the fixture trace.
