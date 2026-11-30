# Prompt 03 — Service catalog, service page, endpoint table (RED)

Copy one block (between `---` rules) into a fresh coding-agent session at the repo root. The
first block is **PR 1** of the spec (new pages, no golden re-capture). The **PR 2** block at the
end is the batched re-capture R3 ([04_IMPLEMENTATION_ROADMAP.md](../04_IMPLEMENTATION_ROADMAP.md)
§4), which collects the captured-page links of specs 01 and 03–10. Never run the two together.

---

You are implementing PR 1 of `docs/observability-specs/specs/03_service_catalog_and_red.md` in the SOBS
repo (Go server in `go/cmd/sobs`, embedded chDB, Jinja-subset templates in repo-root
`templates/`). Read that spec first. It is the source of truth. This prompt adds only how to
work.

**Goal:** a new route `/traces/services` with three modes: service catalog with RED columns,
service page (tiles, timeseries, endpoints table, versions table), and endpoint page (histogram,
slowest and latest-error traces). It reads `otel_traces` only, adds no DDL, and edits no existing
template.

**Hard constraints (read before editing):**
- **Golden corpus.** `go/goldenreplay` byte-diffs every captured route against
  `go/testdata/golden.tar.gz`. This PR must not change any captured byte, so:
  - Don't edit any existing file under `templates/` (`base.html` included). Your only template
    changes are the new `services.html` and `service.html`. Check with
    `git diff --stat main -- templates/`.
  - Don't change existing routes, handlers, SQL, derived-signal views (`v_derived_signals_1m`)
    or `schema.sql`.
  - The Traces nav item gets highlighted without editing `base.html`: the route lives under
    `/traces/` (client-side prefix match in base.html's `syncActiveNavLinks`), and the handler
    passes endpoint `"view_traces"` to `renderPageReq`. Read spec §2 for why.
- **No DDL.** `ensureSchema` never upgrades existing stores (`schema.go:16-31`).
- **`url_for` registration.** `urlmap_gen.go` says "generated, DO NOT EDIT", but its generator
  input no longer exists in the repo. Don't edit it. Add `go/cmd/sobs/urlmap_native.go` with an
  `init()` that sets `endpointPaths["view_services"] = "/traces/services"`, plus a comment
  explaining why.
- **Method guard.** New paths aren't in `rawRouteAllow`, so `route()` registers them
  unguarded. The handler must return 405 with `Allow: GET, HEAD` for other methods.
- **Don't add the new templates to `aiActionPageTemplates`** (`ai_helper_context.go`).
  `actionMetaForID` scans that map in sorted page order and `/api/ai/helper/actions/manifest`
  is captured, so a new entry can change captured bytes. That belongs in the later re-capture PR.
- **`entrySpanPredicate`.** Search for it first (`grep -rn entrySpanPredicate go/cmd/sobs`). If
  spec 01 phase B already created it, reuse it. Otherwise create `go/cmd/sobs/apm_sql.go` with
  exactly the definition in spec §3.1 (root CLIENT spans excluded). The catalog query applies it
  through `countIf`/`quantilesIf`, never in `WHERE`, so services without entry spans still
  appear. Before T18 (spec 02 PR A) most OTLP spans are `INTERNAL`, so only root spans count.
  That's expected; the page shows `—` and a hint for those rows.
- **SQL.** Use `?` params for every user value (service, resource, bounds, Apdex T). Pick sort
  expressions from a Go allowlist. No alias may equal an `otel_traces` column name: ClickHouse
  lets an alias shadow the column in `WHERE`. Compute the window, step, flooring, rates and
  zero-fill in Go (spec §3.5). Floor the bounds for the timeseries query **only**; every other
  query uses the exact window, or fresh spans vanish from the catalog. Don't use `WITH FILL`.
- **Templates.** Use only constructs that already appear in `templates/traces.html` or
  `templates/metrics_anomaly.html`. The engine (`go/internal/render`) is a Jinja subset. Charts
  use the bundled `static/echarts.min.js` with `{{ rows | tojson }}`, the way
  `metrics_anomaly.html` does. No new JS files, CSS frameworks or Go modules.
- **Coverage floor** `go/COVERAGE_FLOOR` (85.0 %) must still pass. FakeDB and unit tests alone
  must cover the new code; the chdb test is extra.
- Locate code by **function name**; line numbers drift: `handleViewTraces`,
  `parseTimeWindowArgs`, `timeWindowConditions`, `renderPageReq`, `route` (`route_guard.go`),
  `traceStatusCode`, `ingestOTLPTraces`.

**Steps:**
1. Read spec §2–§5. Then read `handleViewTraces` and `templates/traces.html` (filters, picker,
   page header macro) and `templates/metrics_anomaly.html` (ECharts block) as patterns.
2. Write the pure helpers and their tests first (TDD): `pageWindow`, `seriesBounds`,
   `bucketAxis` in the shared `go/cmd/sobs/page_window.go` (reuse them if another spec created
   that file first; specs 04–07 and 10 use these exact names), then `fillBuckets`, `apdex`,
   duration/percent/rate formatting, sort allowlists.
3. Write one SQL-builder function per query in spec §4, each returning `(sql string, params
   []any)`. FakeDB tests assert the SQL text and params, and that user values never appear in
   the SQL string.
4. Write `handleViewServices` (mode switch on `service` / `resource`, error → `error_msg`,
   unknown service → empty state with 200, non-GET → 405), the route line next to
   `s.route("/traces", …)` in `server.go`, and `urlmap_native.go`.
5. Write `templates/services.html` and `templates/service.html`. Handler tests must render both
   through the real engine with non-empty rows for all three modes, plus empty and NaN/null
   quantile cases.
6. Write the `//go:build chdb` test (`go/cmd/sobs/services_chdb_test.go`). Open a temp store
   the way `go/internal/store/insert_roundtrip_test.go` does, apply the embedded `schemaSQL`
   (`splitSQLStatements`), insert the span fixture from spec §7.3, run every builder's SQL, and
   assert the counts listed there. Add a `Dockerfile.ci` line that runs it with `-tags chdb`
   next to the goldenreplay run (`Dockerfile.ci:85-86`), or it never runs in CI.
7. Run, from `go/`:
   - `gofmt -l ./cmd/sobs` (expect no output), `go vet ./... && go test ./...`
   - with libchdb: `CHDB_LIB_PATH=… go test -tags chdb -run Services ./cmd/sobs/`
   - replay, which must pass **without** re-capture: `CHDB_LIB_PATH=… go test -tags chdb -run TestGoldenCorpus ./goldenreplay/...`
   - the coverage gate as in `CONTRIBUTING.md` "Coverage floor".
8. Manual check: run the server, send a few OTLP spans (e.g. with `telemetrygen` or a curl of an
   OTLP/JSON body to `/v1/traces` containing a root span, a child, and an error), open
   `/traces/services`, click through to the service and endpoint pages, and confirm the trace
   links open the waterfall. Check light and dark themes and a narrow viewport.

**If no libchdb is available locally** (Linux `.so`; see `go/CHDB_PIN.md` and `versions.env`):
do steps 1–6 and the plain `go test`. Then run the chdb test and the replay in the local-only
`Dockerfile.capture` image (native arm64, see its header) or in CI. If you can't run them, say
so plainly in the PR description and leave the PR as draft.

**Done when:** spec §10's acceptance criteria hold. The PR description lists: the new files, the
replay result (no re-capture), test commands with their results, whether `entrySpanPredicate`
was created or reused, whether T18 has landed (check `ingestOTLPTraces` for the OTLP `kind`
field), and a screenshot of each mode.

---

## PR 2 — batched re-capture R3 (spec 03 §9)

You are implementing the batched captured-page PR described in
`docs/observability-specs/specs/03_service_catalog_and_red.md` §9 in the SOBS repo. Read §9 and
`docs/observability-specs/04_IMPLEMENTATION_ROADMAP.md` §4 first; they list every item and the expected
changed captures. Each item points to its own spec section; that section is the source of truth
for the item.

**Goal:** link the new pages from the captured pages, add their AI action entries, add the
`env`/`version` scope to `/traces`, `/logs` and `/errors`, and wire spec 01's log `query` field.
Then re-capture the golden corpus **once**.

**Hard constraints:**
- **Only merged targets.** For each §9 item, check its target exists first (`grep -n view_
  go/cmd/sobs/urlmap_native.go`, `grep -rn "func compileKV\|logKVProfile\|func parseSvcTagScope"
  go/cmd/sobs`). Drop any item whose target hasn't merged and list it in the PR description as
  deferred to the next batch. Don't implement a target page here.
- **No other re-capture PR may be open.** If one is, wait for it to merge, then rebase.
- **One commit per item**, re-capture last, in its own commit, so a reviewer can map each
  changed capture to one item.
- **Spec 10 PR 5 ships whole or not at all** (spec 10 §7): the handler condition (added only
  when a scope is set, so the default SQL text stays the same), the `_svctag_scope.html` selector,
  hidden form inputs, and scope-keeping pagination/sort links, on `/traces`, both `/logs`
  branches and `/errors`. Never read `env` in `baseContext` or `base.html`: the captured
  `/api/setup-wizard/steps` cases use `env` with another meaning.
- **AI action entries.** `actionMetaForID` scans `aiActionPageTemplates` in sorted page order,
  so add all new entries in this PR and expect `get__api_ai_helper_actions_manifest` to change.
- **The 4 `get__api_traces_span*` cases must not change.** Spec 08 PR 4 (spec 08 §10) adds the
  Flame graph button and switches the waterfall's raw-span panel to `detail=1` through the new
  `static/sobs-span-detail.js`; the API's non-detail path stays byte-identical.
- **Spec 01 `query`:** compile with `compileKV(query, logKVProfile)` at save (flash on error),
  store the text, recompile on each tick. `/api/notifications/check` responses must not change.
- **`_svctag_scope.html`.** If `templates/_svctag_scope.html` doesn't exist yet, create it as
  prompt 10's PR 2 step 1 describes; don't make a second selector.
- **Coverage floor** `go/COVERAGE_FLOOR` (85.0 %, gate in `CONTRIBUTING.md` "Coverage floor"),
  `gofmt -l ./cmd/sobs` empty, `go vet ./...` clean.

**Steps:**
1. Make the per-item list: present targets vs. deferred.
2. Implement each present item from its spec section; run `go test ./...` after each.
3. Re-capture from `go/`: `CHDB_LIB_PATH=… SOBS_GOLDEN_CAPTURE=1 go test -tags chdb -run
   TestCaptureGolden -v ./goldenreplay/...` (on a Mac use `Dockerfile.capture`, see spec 00
   "Golden corpus impact"). Then `TestGoldenCorpus` must pass.
4. Diff the archive's entry list against the expected set in roadmap §4 (R3). Every changed
   capture must map to one item. Explain or revert anything else.
5. Manual check: open `/traces`, a trace detail, `/logs`, `/errors`, `/metrics`, `/settings`,
   `/settings/notifications` and the summary page; follow every new link; set `env` and page
   through `/logs` to confirm the scope survives page 2.

**If no libchdb is available** (Linux `.so`; see `go/CHDB_PIN.md` and `versions.env`):
implement and unit-test, then run the capture in the local-only `Dockerfile.capture` image (see
its header) or CI. A re-capture PR without a real capture can't merge; leave it as draft.

**Done when:** spec 03 §9's items (minus the deferred ones) are in, the replay passes on the
new archive, and the PR description lists: items done, items deferred, every changed capture
mapped to its item, and test commands with results.
