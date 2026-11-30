# Prompt 00 — Quick fixes (X2, X3, chart percentiles)

Copy everything below the line into a fresh coding-agent session at the repo root.

---

You are implementing `docs/observability-specs/specs/00_quick_fixes.md` in the SOBS repo (Go server
in `go/cmd/sobs`, embedded chDB, Jinja-style templates in `templates/`). Read that spec first.
It is the source of truth. This prompt adds only how to work.

**Goal:** one PR that fixes three small defects:
1. The traces help text claims the regex matches attributes. Fix the text.
2. The chart builder's `otel_traces` source uses a column that doesn't exist (`TimestampTime`).
   Use `Timestamp`.
3. The `time_series_percentiles` template calls mean+3σ "p95". Compute real rolling
   percentiles and keep the `p95`/`p99` column names.

**Hard constraints (read before editing):**
- **Golden corpus.** `go/goldenreplay` byte-diffs every captured route against
  `go/testdata/golden.tar.gz`. All three fixes change captured output, so you must run one
  intentional re-capture at the end, and its diff must touch only the routes listed in the
  spec's "Golden corpus impact" table. Do not change any other HTML/JSON output. Don't touch
  `templates/base.html` (the nav is in every captured page).
- **Coverage floor** `go/COVERAGE_FLOOR` (85.0 %) must still pass. New code needs tests in the
  same PR.
- **No new dependencies.** No refactors beyond the lines named in the spec. Don't rename the
  template id or its columns: `chart_render.go:17` binds `p95`/`p99` by name and saved
  dashboards store the id.
- Locate code by **function name**, not just line number. Lines drift. Functions:
  `compileBuilderSQL` (`chart_builder_sql.go`), `countPerMinuteSeries`, `handleViewTraces`
  regex clause (`handlers_pages.go`, `appendRegexExpressionClauses(... "SpanName" ...)`).

**Steps:**
1. Edit `templates/traces_help.html` (the regex row, currently line 58).
2. In `compileBuilderSQL` `case "otel_traces"`, change `TimestampTime` to `Timestamp` in both
   the WHERE and the `toStartOfMinute(...)` bucket. Leave `case "otel_logs"` alone.
3. In `compileBuilderSQL` `case "time_series_percentiles"`, replace the p95/p99 expressions with
   `quantile(0.95|0.99)(value) OVER (ORDER BY time ROWS BETWEEN 59 PRECEDING AND CURRENT ROW)`.
   If the pinned chDB rejects that, use the `arrayReduce` fallback in the spec.
4. If the chart-editor help mentions this template, add one sentence explaining p95/p99.
5. Update the existing SQL-text unit tests named in the spec's Tests section, and add the
   `otel_traces`-has-no-`TimestampTime` assertion.
6. Add the `//go:build chdb` execution test from the spec: every template × every builder
   source compiles and executes on an empty schema without error.
7. Run, from `go/`:
   - `go vet ./... && go test ./...`
   - with libchdb: `CHDB_LIB_PATH=… go test -tags chdb ./cmd/sobs/ -run <YourExecTest>`
   - re-capture: `CHDB_LIB_PATH=… SOBS_GOLDEN_CAPTURE=1 go test -tags chdb -run TestCaptureGolden -v ./goldenreplay/...`
   - replay: `CHDB_LIB_PATH=… go test -tags chdb -run TestGoldenCorpus ./goldenreplay/...`
   - coverage gate as in `CONTRIBUTING.md` "Coverage floor".

**If no libchdb is available locally** (it is a Linux `.so`; see `go/CHDB_PIN.md` and
`versions.env` for the pinned version, and `scripts/start_ollama_ai_test_go.sh:27-34` for the
paths it is looked up at): finish steps 1–6. Then run the chdb steps in the local-only
`Dockerfile.capture` image (native arm64, made for re-capturing on Apple Silicon/colima;
`docker run` it with `go/testdata` bind-mounted, see its header), or in CI. Do not hand-edit
`golden.tar.gz`. The new chdb execution test only runs in CI if you add it to the
`Dockerfile.ci` test chain (spec, Tests section). Do that in this PR. If you
cannot re-capture, say so plainly in the PR description, list the routes that will need it,
and leave the PR as draft.

**Done when:** the spec's four acceptance items hold. The PR description lists: the captured
routes whose bytes changed (expected: `get__traces_help`,
`post__api_dashboards_spec_compile__tmpl_derivedsignal_traces`, and the
`time_series_percentiles` compile/preview cases), test commands run with their results, and
whether the `quantile … OVER` form or the fallback was used.
