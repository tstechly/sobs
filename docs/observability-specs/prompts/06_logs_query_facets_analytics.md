# Prompt 06 — Log explorer (`key:value` search, volume chart, facets, analytics, patterns)

Four PRs, one prompt each. Copy the **Common** block plus **exactly one** PR block into a fresh
coding-agent session at the repo root. Order: PR 1, PR 2, then PR 3 and PR 4 (either order; PR 4's
`group=pattern` needs PR 3). Links from captured pages (`/logs`, `logs_help.html`) are **not**
part of these. They go into the single batched re-capture PR in spec 03 §9.

---

## Common (copy with every PR block)

You are implementing part of `docs/observability-specs/specs/06_logs_query_facets_analytics.md` in the
SOBS repo (Go server in `go/cmd/sobs`, embedded chDB, Jinja-subset templates in repo-root
`templates/`). Read the spec first; it is the source of truth. It builds on
`docs/observability-specs/specs/05_trace_explorer_search_and_facets.md` §2–§8 (the `key:value` compiler
and the trace explorer), so read those sections too. This prompt only adds how to work.

**Hard constraints (read before editing):**
- **Golden corpus.** `go/goldenreplay` byte-diffs every captured route against
  `go/testdata/golden.tar.gz`. This work must not change a single captured byte:
  - Don't edit any existing file under `templates/` (`base.html`, `logs.html`, `logs_help.html`
    included). Check with `git diff --stat main -- templates/`: only `logs_explore.html` may
    appear.
  - Don't change `handleViewLogs`, `computeLogStats`, `computeAdvancedLogAnalysis`,
    `fingerprintLogMessage`, `translateLogsSQLWhere`, existing SQL strings or `schema.sql`.
  - Don't add the page to `aiActionPageTemplates` (`ai_helper_context.go`). The AI action
    manifest is captured.
  - The Logs nav item is highlighted without editing `base.html`: the route is under `/logs/`
    (client-side prefix match), and the handler passes endpoint `"view_logs"` to
    `renderPageReq`. Comment this in code.
- **No DDL.** Read `otel_logs` and `sobs_log_attr_keys` only.
- **SQL safety.** Every user value is a `?` arg, including attribute keys (`LogAttributes[?]`),
  group-by, facet, column and `of` keys. Spliced tokens are only fixed column names, function
  names and numeric literals from Go. `inlineParams` (`go/internal/store/params.go`) substitutes
  `?` client-side and **skips `?` inside quoted literals**, so generated SQL must never contain a
  quote character (spec 05 §2.4 contract; fixed strings like `'0'` or `''` become args too).
  Build text and args in the same function, in the same order.
- **No alias may equal an `otel_logs` column name** (list in spec 06 §4). Use lower-case aliases.
  The spec's SQL is **unexecuted**. The chdb test decides; fix the SQL where it disagrees and
  note it in the PR.
- **Time window.** Use spec 06 §4.0's four-condition `<W>` (exact `Timestamp` bounds plus
  whole-second `TimestampTime` bounds, upper one `<=`) in every `otel_logs` query. Don't change
  `timeWindowConditions` itself; it is shared with captured pages.
- **`@` rule.** `@k` always means `LogAttributes[k]`, even for reserved names (`@level`,
  `@service`). Bare reserved keys mean the reserved field.
- **`url_for`.** Don't edit `urlmap_gen.go`. Add `view_log_explore` in
  `go/cmd/sobs/urlmap_native.go`'s `init()`, creating the file if no earlier spec has.
- **Method guard.** `/logs/explore` isn't in `rawRouteAllow`. Return 405 with
  `Allow: GET, HEAD` for other methods.
- **Reuse, don't duplicate:** `compileKV`/`kvGroupExpr`/`kvTerm`/`kvAppend` (`kvquery.go`),
  `pageWindow`/`seriesBounds`/`bucketAxis` (`page_window.go`), `timeWindowConditions`,
  `normalizeChTimestampTime`, `parseLimit`, `parseOffset`, `renderPageReq`,
  `publicDashboardQueryError`, the spec 05 `SETTINGS` constants. Find each with
  `grep -rn "func <name>\|const <name>" go/cmd/sobs`. If one doesn't exist yet, create it where
  spec 05 §6 / spec 06 §7 says, with the definition from spec 03 §3.1/§3.5 or spec 04 §2.2.
- **Templates.** Only constructs already in `templates/logs.html`, `templates/traces.html` or
  `templates/metrics_anomaly.html`. ECharts via `static/echarts.min.js` and `| tojson`, as in
  `metrics_anomaly.html`. Native `<datalist>` and `<details>`. No new JS files, CSS frameworks or
  Go modules. Truncate text in Go on rune boundaries.
- **Errors never 500.** Compile errors and chDB errors render the page with `error_msg`. A
  compile error runs no query.
- **Coverage floor** `go/COVERAGE_FLOOR` (85.0 %): unit, fuzz-seed and FakeDB tests alone must
  cover the new code. The chdb test is extra and needs its own `Dockerfile.ci` line, because CI
  runs chdb tests only for `./goldenreplay/...` (`Dockerfile.ci:85-86`). If spec 05's chdb test
  line already exists, extend the `-run` pattern instead of adding a second line.

**Verification (every PR), from `go/`:**
- `gofmt -l ./cmd/sobs` prints nothing; `go vet ./... && go test ./...` passes
- with libchdb: `CHDB_LIB_PATH=… go test -tags chdb -run LogExplore ./cmd/sobs/`
- replay must pass **without** re-capture:
  `CHDB_LIB_PATH=… go test -tags chdb -run TestGoldenCorpus ./goldenreplay/...`
- the coverage gate as in `CONTRIBUTING.md` "Coverage floor"

**No local libchdb?** (Linux `.so`, see `go/CHDB_PIN.md`.) Do everything else and run plain
`go test`. Then run the chdb test and replay in the local-only `Dockerfile.capture` image or in
CI. If you can't, say so in the PR description and leave the PR as a draft.

**PR description lists:** new files, replay result (no re-capture), test commands with results,
which shared helpers were reused or created, and for PR 2–4 screenshots (light, dark, narrow
viewport).

---

## PR 1 — log profile for the `key:value` compiler

**Precondition:** spec 05 PR 1 merged (`grep -n "func compileKV" go/cmd/sobs/kvquery.go`). If it
isn't, stop and implement spec 05 PR 1 first (prompt 05, PR 1 block).

**Goal:** spec 06 §2. `logKVProfile` (reserved keys table §2.2, status buckets over
`SeverityNumber`, `level` as an alias of `status`, `trace_id`/`span_id` over
`lower(TraceId)`/`lower(SpanId)`, env/version/host over **`LogAttributes`**, `FreeText =
["Body"]`), the new `kvField.EnumLabel` member (§2.3), the `@` rule (§2.1) in the compiler for
both profiles, and `kvGroupExpr` support (§2.4). No handler uses it yet. Spec 01's `log`
condition type uses it once merged.

**Steps:**
1. Read spec 06 §2, spec 05 §2, `kvquery.go`, `severityNumber` (`ai_emit.go`) and the
   `otel_logs` writers it cites (`otlp_ingest.go` log and span-error rows, `handlers_v1_ingest.go`
   `/v1/errors` and RUM rows).
2. TDD: add the §2.2 rows to the table tests (exact SQL and args) **before** the code, plus the
   `@` rule cases in both profiles, every status synonym, an unknown status error listing the
   allowed values, and the `EnumLabel` invariant test (spec §2.3).
3. Implement. Keep the profile next to `traceKVProfile`. If the `@` rule changes any spec 05
   test expectation, the old expectation was wrong; say so in the PR.
4. Run `FuzzCompileKV` seeds against both profiles; add status-label seeds to
   `FuzzKVTermRoundTrip`.
5. chdb test `TestLogExploreKVSemantics` in `go/cmd/sobs/log_explore_chdb_test.go`: temp store as
   in `go/internal/store/insert_roundtrip_test.go`, `schemaSQL` via `splitSQLStatements`, insert
   the rows from spec §8.4 **through `insertRowsNormalized`**, and assert the exact matched row
   sets and `countIf(TimestampTime != toDateTime(Timestamp)) = 0`. (The 0.4 s boundary row is
   asserted in PR 2, which builds `<W>`.) Add or extend the `Dockerfile.ci` line.

**Done when:** spec §12 PR 1 criteria hold and the PR touches no handler or template.

---

## PR 2 — `/logs/explore`: volume chart, list, facets, key autocomplete

**Precondition:** PR 1 merged (`grep -n "logKVProfile" go/cmd/sobs/kvquery.go`).

**Goal:** spec 06 §3 and §4. Volume chart stacked by status over the exact window with the
total in the header, the list (`cols`, `sort`, attributes `<details>`, trace and context links,
`limit + 1` paging with the full tiebreak), the facet panel (7 fixed facets plus `facets=`,
bucket `0` hidden), the key datalist over `RecordType IN ('log', 'resource', 'scope')`, and the
cheat sheet (every §2.2 row, the `@` rule, "`service:` is the fastest filter", "NOTICE counts as
info").

**Steps:**
1. Read spec 06 §3, §4, §7, spec 05 §3–§4 and §6, `handleViewLogs`, `templates/logs.html` and
   `templates/metrics_anomaly.html`.
2. TDD the pure parts: param parsing and allowlists (`viz`, `sort`, `cols`, `facets`, `limit`
   capped at 500), `<W>` text and args, status label/colour map, rune-safe truncation, sorted
   attributes, context-link bounds (±60 s), facet link building with `EnumLabel`.
3. One builder func per query (volume, list, facets, key catalog), each returning `(sql, args)`,
   with the `SETTINGS` suffix except the key catalog.
4. `handleViewLogExplore`, the route line next to `s.route("/logs", …)` (`server.go`), the
   `urlmap_native.go` entry and `templates/logs_explore.html`. Volume chart: stacked bars,
   `toolbox.feature.dataZoom`, server-precomputed `drill_q` per status series.
5. FakeDB handler tests rendering the real template (spec §8.3, PR 2 parts). Assert that a
   compile error makes **no** DB call and that no user value appears in SQL text.
6. Extend the chdb test with every §4 builder (volume sum = row count, tiebreak order on shared
   timestamps, facet `LIMIT 5 BY`, bucket `0` hidden) and the §4.0 boundary row (0.4 s into the
   window's last second is included).
7. Manual check: run the server, POST OTLP logs to `/v1/logs` as in spec §12's manual check, and
   try `EXPLAIN indexes = 1` on the list query (from `/query` or a test) to see the partition
   condition. On a real, older store run
   `SELECT countIf(TimestampTime != toDateTime(Timestamp)) FROM otel_logs` once: it must be `0`,
   otherwise drop the `TimestampTime` bounds (spec §4.0). Note both results in the PR.

**Done when:** spec §12 PR 2 criteria hold.

---

## PR 3 — analytics (`viz=timeseries`, `viz=toplist`)

**Precondition:** PR 2 merged.

**Goal:** spec 06 §5. `exploreSource` (create-or-reuse with spec 05 PR 3, §5.1), the log measure
allowlist (§5.2: `count`, `error_rate`, `unique`, `avg`/`min`/`max`/`sum`, `p50`–`p99`, with
`of=@k` where needed), step A/B timeseries and the top list with drill-down links, under the
volume chart.

**Steps:**
1. `grep -rn "exploreSource\|func.*[Ss]tepA\|toplist" go/cmd/sobs` to see whether spec 05 PR 3
   landed. If it did, move its builders onto `exploreSource` **without changing their SQL
   text**; its FakeDB tests must stay green unchanged. If not, create `explore_source.go` with
   the logs source only.
2. TDD: measure allowlist and `of` handling (missing `of` → form message, no query), `unique`
   using `nullIf(…, ?)`, `toFloat64OrNull` wrapping, args order when `<G>` appears twice,
   `group=status` labels, `(none)` group, fill policy (only `count` zero-fills).
3. Wire into the handler and template. Inline JS under ~40 lines (drag-zoom, click drill-down
   from server-side `drill_q`).
4. FakeDB tests for each measure, grouped and ungrouped; chdb assertions per measure.
5. Browser check: `viz=toplist&group=service&measure=error_rate`, `viz=timeseries&group=status`,
   a numeric `p95` over an attribute, drag-zoom and a drill-down click.

**Done when:** spec §12 PR 3 criteria hold.

---

## PR 4 — patterns (`viz=patterns`, `pattern:` key, `group=pattern`)

**Precondition:** PR 2 merged (PR 3 too if you wire `group=pattern`; otherwise leave that for a
follow-up and say so).

**Goal:** spec 06 §6. `logFingerprintSQL` (one SQL expression, regex sources taken from the Go
`reFp*` vars, `substringUTF8` truncation, quote-free), the `kvPattern` kind with the ASCII-fragment
prefilter and the `(empty message)` exception, the two-step sampled patterns view with +/− links
over the full window, and `kvGroupExpr("pattern")`.

**Traps (read twice):** don't touch `fingerprintLogMessage` (captured `analyze` output). Don't
promise equality with it; the SQL expression is its own source of truth. The prefilter must never
drop a matching row, which is why fragments are ASCII-only and `(empty message)` has none. No
link for a pattern that isn't valid UTF-8. `logFingerprintSQL` is a stable contract (spec 01
monitors can store `pattern:` queries), so pin its output with an exact-string test.

**Steps:**
1. Read spec 06 §6 and `fingerprintLogMessage` (`handlers_pages_logs_errors.go`).
2. TDD: exact-string test of `logFingerprintSQL`, fragment picker cases (placeholders, spaces,
   non-ASCII, ties, < 4 bytes, a 160-character value whose last fragment must be discarded
   because the cut may sit inside a placeholder), `pattern:` compile shapes and errors, `kvTerm("pattern", v)`
   round trip, sample header text, invalid-UTF-8 → no link.
3. Builders for step 1 (cutoff) and step 2 (clusters); wire `viz=patterns` and the template
   table.
4. chdb test: for every pattern step 2 returns, the count of `<W> AND <pattern:"pat">` over the
   same rows equals its `n`, and removing the prefilter changes no count. Include the bodies from
   spec §8.4 (UUID, hex, quoted strings, > 160 characters with multi-byte characters, empty).
5. Browser check: repeated bodies differing only in a number collapse into one `<n>` pattern;
   `+` shows only those logs and the volume chart shows their trend; `−` hides them.

**Done when:** spec §12 PR 4 criteria hold.
