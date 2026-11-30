# Prompt 05 — Trace explorer (`key:value` search, trace list, facets, group-by views)

Three PRs, one prompt each. Copy the **Common** block plus **exactly one** PR block into a fresh
coding-agent session at the repo root. Order: PR 1, then PR 2, then PR 3. Links from captured
pages (`/traces`, `traces_help.html`) are **not** part of these. They go into the single
batched re-capture PR in spec 03 §9.

---

## Common (copy with every PR block)

You are implementing part of `docs/observability-specs/specs/05_trace_explorer_search_and_facets.md` in
the SOBS repo (Go server in `go/cmd/sobs`, embedded chDB, Jinja-subset templates in repo-root
`templates/`). Read the spec first. It is the source of truth. This prompt only adds how to work.

**Hard constraints (read before editing):**
- **Golden corpus.** `go/goldenreplay` byte-diffs every captured route against
  `go/testdata/golden.tar.gz`. This work must not change a single captured byte:
  - Don't edit any existing file under `templates/` (`base.html`, `traces.html` and
    `traces_help.html` included). Check with `git diff --stat main -- templates/`: only
    `traces_explore.html` may appear.
  - Don't change `handleViewTraces`, existing SQL strings, views or `schema.sql`.
  - Don't add the page to `aiActionPageTemplates` (`ai_helper_context.go`). The AI action
    manifest is captured.
  - The Traces nav item is highlighted without editing `base.html`: the route is under
    `/traces/` (client-side prefix match), and the handler passes endpoint `"view_traces"` to
    `renderPageReq`. Comment this in code.
- **No DDL.** `ensureSchema` never upgrades existing stores. Read `otel_traces` and
  `sobs_log_attr_keys` only.
- **SQL safety.** Every user value is a `?` arg, including attribute keys (`SpanAttributes[?]`),
  group-by keys, facet keys and column keys. Spliced tokens are only fixed column names and
  function names from Go allowlists. `inlineParams` (`go/internal/store/params.go`) substitutes
  `?` client-side and **skips `?` inside quoted literals**, so the compiler must never emit a
  quote character (spec §2.4 contract). Args must be in text order: build text and args in the
  same function, in the same order.
- **No alias may equal an `otel_traces` column name** (`Timestamp`, `Duration`, `SpanName`,
  `ServiceName`, `StatusCode`, `SpanKind`, `TraceId`, `SpanId`, …). Use lower-case aliases. The
  spec's SQL is **unexecuted**. The chdb test decides, and you fix the SQL where it disagrees.
- **`url_for`.** Don't edit `urlmap_gen.go`. Add `view_trace_explore` in
  `go/cmd/sobs/urlmap_native.go`'s `init()`, creating the file if spec 03 hasn't.
- **Method guard.** `/traces/explore` isn't in `rawRouteAllow`. Return 405 with
  `Allow: GET, HEAD` for other methods.
- **Reuse, don't duplicate:** `entrySpanPredicate` (`apm_sql.go`), `pageWindow`/`seriesBounds`/
  `bucketAxis` (`page_window.go`), `timeWindowConditions`, `normalizeChTimestampTime`,
  `parseLimit`, `parseOffset`, `renderPageReq`, `publicDashboardQueryError`. Find each with
  `grep -rn "func <name>\|const <name>" go/cmd/sobs`. If spec 01/03/04 hasn't created one yet,
  create it in the file named in spec 05 §6 with the definition given in spec 03 §3.1/§3.5 or
  spec 04 §2.2.
- **Templates.** Only constructs already in `templates/traces.html` or
  `templates/metrics_anomaly.html`. ECharts via `static/echarts.min.js` and `| tojson`, as in
  `metrics_anomaly.html`. Native `<datalist>` and `<details>`. No new JS files, CSS frameworks or
  Go modules.
- **Errors never 500.** Compile errors and chDB errors render the page with `error_msg`. A
  compile error runs no query.
- **Coverage floor** `go/COVERAGE_FLOOR` (85.0 %): unit, fuzz-seed and FakeDB tests alone must
  cover the new code. The chdb test is extra and needs its own `Dockerfile.ci` line, because CI
  runs chdb tests only for `./goldenreplay/...` (`Dockerfile.ci:85-86`).

**Verification (every PR), from `go/`:**
- `gofmt -l ./cmd/sobs` prints nothing; `go vet ./... && go test ./...` passes
- with libchdb: `CHDB_LIB_PATH=… go test -tags chdb -run TraceExplore ./cmd/sobs/`
- replay must pass **without** re-capture:
  `CHDB_LIB_PATH=… go test -tags chdb -run TestGoldenCorpus ./goldenreplay/...`
- the coverage gate as in `CONTRIBUTING.md` "Coverage floor"

**No local libchdb?** (Linux `.so`, see `go/CHDB_PIN.md`.) Do everything else and run plain
`go test`. Then run the chdb test and replay in the local-only `Dockerfile.capture` image or in
CI. If you can't, say so in the PR description and leave the PR as a draft.

**PR description lists:** new files, replay result (no re-capture), test commands with results,
which shared helpers were reused or created, and for PR 2/3 screenshots (light, dark, narrow
viewport).

---

## PR 1 — `key:value` compiler (`go/cmd/sobs/kvquery.go`)

**Goal:** spec §2. `compileKV`, `kvGroupExpr`, `kvTerm`, `kvAppend`, `traceKVProfile`, the
semconv alias map, and the duration-unit parser. No handler uses them yet. Two traps to read
twice in spec §2: numeric comparisons are wrapped in `ifNull(…, 0)` so that `NOT` keeps
keyless spans, and every "add a filter" path goes through `kvAppend`, which parenthesizes `q`.
`a OR b` plus a term must narrow the result.

**Steps:**
1. Read spec §2 completely, then `handleViewTraces` (the `attrGet` alias lines and trace-id
   lower-casing) and `inlineParams`.
2. TDD with a table-driven `kvquery_test.go`: write the §2.2 rows as cases (exact SQL and args)
   **before** the parser. Then precedence, limits and error positions (spec §7.1).
3. Implement a small hand-written lexer plus a recursive-descent parser into an AST, then compile
   the AST. No parser generator and no regex-based parsing of the whole query. ponytail: one
   file; split only if it passes ~400 lines.
4. Add `FuzzCompileKV` and `FuzzKVTermRoundTrip` (spec §7.2) with the seed corpus. Run
   `go test -run Fuzz ./cmd/sobs/` (seeds), then `go test -fuzz FuzzCompileKV -fuzztime 60s
   ./cmd/sobs/` locally once, and commit any crasher it finds as a seed.
5. chdb semantic test `TestTraceExploreKVSemantics` in
   `go/cmd/sobs/trace_explore_chdb_test.go`: temp store as in
   `go/internal/store/insert_roundtrip_test.go`, `schemaSQL` via `splitSQLStatements`, insert the
   spans in spec §7.4, and assert the exact matched `SpanId` set for each query. Add the
   `Dockerfile.ci` line.

**Done when:** spec §11 PR 1 criteria hold. `go test ./cmd/sobs/ -run 'KV|Fuzz'` is green, and
the PR touches no handler or template.

---

## PR 2 — `/traces/explore` list views, facets, key autocomplete

**Precondition:** PR 1 merged (`grep -n "func compileKV" go/cmd/sobs/kvquery.go`).

**Goal:** spec §3 and §4. Span list and trace list for `q`/`scope`/`cols`/`sort`/pagination, the
facet panel with +/− links built by `kvAppend(q, kvTerm(…))` (count only, no link, when the
value is outside the enum map or `kvAppend` returns `ok=false`), the key datalist and the cheat
sheet. Append the `SETTINGS max_execution_time/max_memory_usage` constants from spec §8 and map
both errors to the "query too heavy" message.

**Steps:**
1. Read spec §3, §4 and §6, `handleViewTraces`, `templates/traces.html` and
   `templates/metrics_anomaly.html`.
2. TDD the pure parts: param parsing and allowlists (`scope`, `list`, `sort`, `cols`, `facets`,
   `limit` capped at 500), the facet index → label map, the step-1/step-2 join and the
   "(no root)" fallback, and facet link building.
3. One builder func per query (span list, trace step 1, trace step 2, facets, key catalog), each
   returning `(sql, args)`. Fetch `limit + 1` rows for the "Next" link. No `COUNT(*)`.
4. `handleViewTraceExplore`, the route line next to `s.route("/traces", …)` (`server.go`), the
   `urlmap_native.go` entry and `templates/traces_explore.html`.
5. FakeDB handler tests rendering the real template (spec §7.3, list parts). Assert that a
   compile error makes **no** DB call.
6. Extend the chdb test with every §4 builder (padded root, no-root trace, `LIMIT 5 BY`,
   `toString` tuple typing).
7. Manual check in a browser: run the server, POST a few OTLP spans to `/v1/traces` (with
   `http.route` and `http.response.status_code` attributes), and walk through spec §11's manual
   check. Click a facet + and −, and switch between the trace list and the span list.

**Done when:** spec §11 PR 2 criteria hold.

---

## PR 3 — visualizations (`viz=timeseries`, `viz=toplist`)

**Precondition:** PR 2 merged.

**Goal:** spec §5. `group` (via `kvGroupExpr`), `measure` and `top`. A timeseries (top-N groups
from step A, then step B on the floored window) and a top list (bar chart + table with drill-down
links). Click-drag zoom and click-to-list drill-down in inline JS.

**Steps:**
1. Read spec §5 and spec 04 §2.2 (fill policy: only `count` zero-fills; every other measure
   leaves `null` gaps).
2. TDD: the measure allowlist, args order when `<G>` appears twice, `(none)` for the empty group,
   fill policy per measure, the toplist-without-group state (no query), and the per-series
   `drill_q` the server precomputes with `kvAppend` (the JS never builds query text, it only
   sets URL params).
3. Builders for step A, step B and the top list. Wire them into the handler and template. Keep
   the JS inline and under ~40 lines; use ECharts' own `toolbox.feature.dataZoom` and the
   `datazoom`/`click` events.
4. FakeDB tests for grouped/ungrouped timeseries and the top list. Add chdb assertions for step
   A/B and the top list.
5. Browser check: drag-select a range on the chart (the URL gets `from_ts`/`to_ts`), click a point
   (list view for that bucket and group), click a top-list row.

**Done when:** spec §11 PR 3 criteria hold.
