# Prompt 10 — Service tagging (env scoping) and deployment tracking

Four PRs, one prompt each. Copy the **Common** block plus **exactly one** PR block into a fresh
coding-agent session at the repo root. Order: PR 1 first, then PR 2 and PR 3 in either order,
then PR 4. Spec PR 5 (scope on the captured `/traces`, `/logs`, `/errors`) is **not** here: it
goes into the batched re-capture PR of spec 03 §9.

---

## Common (copy with every PR block)

You are implementing part of `docs/observability-specs/specs/10_service_tagging_and_deployments.md`
in the SOBS repo (Go server in `go/cmd/sobs`, embedded chDB, Jinja-subset templates in
repo-root `templates/`). Read the spec first. It is the source of truth. This prompt only adds
how to work.

**Hard constraints (read before editing):**
- **Golden corpus.** `go/goldenreplay` byte-diffs every captured route against
  `go/testdata/golden.tar.gz`. Change no captured byte:
  - Don't edit any existing template. New templates (`_svctag_scope.html`, the compare page) are new
    files. Check with `git diff --stat main -- templates/ static/`.
  - Don't touch `handleViewTraces`, `handleViewLogs`, or the SQL of `handleViewErrors`. The
    only allowed edit there is PR 3's extraction of `errorGroupTypeSQL`, and the grouped SQL
    string must stay byte-identical (a test asserts the full string).
  - **No global env handling.** Don't read `env` in `baseContext`, `base.html` or middleware.
    The captured `/api/setup-wizard/steps` cases send `env=prod|dev|staging` with another
    meaning.
  - Don't add pages to `aiActionPageTemplates` (the AI action manifest is captured).
  - Nav highlight comes for free: routes stay under `/traces/` and handlers pass endpoint
    `"view_traces"` to `renderPageReq`. Comment this.
- **No DDL.** Read `otel_traces`, `otel_logs` (through `errorSourcesSQL`), `otel_metrics_gauge`,
  `sobs_apps`, `sobs_app_releases` only.
- **One expression per tag.** Env and version SQL come only from `svcTagEnvExpr`/`svcTagVersionExpr`
  in `go/cmd/sobs/svctag_sql.go`. If `kvquery.go` (spec 05) exists and has its own `<fieldEnv>`,
  switch it to `svcTagEnvExpr` in the same PR and keep its tests green.
- **SQL safety.** Every user value (`service`, `env`, `version`, `a`, `b`, bounds) is a `?`
  arg. Map column names come from Go constants. Generated SQL holds only fixed, balanced,
  `?`-free literals, because `inlineParams` (`go/internal/store/params.go`) skips `?` inside
  quotes. Assert `strings.Count(sql, "?") == len(args)` for every builder. No alias may equal a
  column name of the table it reads. The spec's SQL is **unexecuted**: the chdb test decides.
- **Lookback, not window.** Version history, error types and the compare page read
  `[to − 30 d, to)` (spec §4), never only the display window.
- **Errors never 500.** A failed or timed-out query (`SETTINGS max_execution_time = 10`)
  renders its section with a short message. The rest of the page still renders.
- **`url_for`.** Don't edit `urlmap_gen.go`. Register new endpoints in
  `go/cmd/sobs/urlmap_native.go`'s `init()` (create it if spec 03 hasn't). New exact paths
  aren't in `rawRouteAllow`: return 405 with `Allow: GET, HEAD` for other methods.
- **Templates.** Only constructs already used in `templates/traces.html` or
  `templates/metrics_anomaly.html`, plus `{% include %}` (see `logs.html:920`). ECharts from
  `static/echarts.min.js` with `{{ payload | tojson }}`. All URLs precomputed in Go with
  `svcTagScope.keep`. No CSS frameworks or Go modules.
- **Coverage floor** `go/COVERAGE_FLOOR` (85.0 %): unit and FakeDB tests alone must cover the
  new code (FakeDB fixtures give timestamps and `UInt64`s as strings). The chdb test is extra
  and needs its own `Dockerfile.ci` line, because CI runs chdb tests only for
  `./goldenreplay/...`.

**Verification (every PR), from `go/`:**
- `gofmt -l ./cmd/sobs` prints nothing; `go vet ./... && go test ./...` passes
- with libchdb: `CHDB_LIB_PATH=… go test -tags chdb -run 'SvcTag|Deploy' ./cmd/sobs/`
- replay must pass **without** re-capture:
  `CHDB_LIB_PATH=… go test -tags chdb -run TestGoldenCorpus ./goldenreplay/...`
- the coverage gate as in `CONTRIBUTING.md` "Coverage floor"

**No local libchdb?** (Linux `.so`, see `go/CHDB_PIN.md`.) Do everything else and run plain
`go test`. Then run the chdb test and replay in the local-only `Dockerfile.capture` image or in
CI. If you can't, say so in the PR description and leave the PR as a draft.

**PR description lists:** new files, replay result (no re-capture), test commands with results,
which of specs 02 PR B / 03 / 04 / 05 / 06 / 07 had landed (they decide which pages PR 2 could
touch), and screenshots (light, dark, narrow).

---

## PR 1 — `svctag_sql.go` + `/v1/errors` fields

Goal: spec §3. No route, no template.

Steps:
1. Create `go/cmd/sobs/svctag_sql.go` with `svcTagEnvExpr`, `svcTagVersionExpr`, `svcTagScope`,
   `parseSvcTagScope`, `(svcTagScope).conds`, `(svcTagScope).keep`, and `svcTagEnvValues` with the three
   signal variants and scan bounds of spec §3.3 (`LIMIT 101`, `''` shown as `none`, the
   selected value always present).
2. If `kvquery.go` exists, make its `env`/`version` fields call the two expression functions.
3. In `handleV1Errors`, after `attrs := rumStringifyAttrs(attrsIn)`, map top-level `version` →
   `service.version` and `environment` → `deployment.environment.name` **only when non-empty
   and not already present** (for env: neither semconv key). Don't set empty strings.

Tests: the `svcTagScope` table from spec §8 (absent, `""`, `*`, `none`, value, 201 bytes, `keep`);
`?`-count on every builder; FakeDB for `svcTagEnvValues` (each signal's SQL text, the 101-row
truncation, `none` mapping); `/v1/errors` with `{}`, with top-level fields, and with both
top-level and `attributes` (attributes win). chdb: rows tagged with each semconv key and
untagged rows; assert the env list and that scope `none` matches only untagged rows.

Manual check: `curl -XPOST localhost:<port>/v1/errors -d '{"service":"s","version":"1.2","environment":"prod"}'`,
then the row's `LogAttributes` holds both keys.

---

## PR 2 — scope on the new pages

Goal: spec PR 2 and §7. Touch only pages that exist on `main` **and are not captured**: spec 03
`/traces/services` (all modes), spec 05 `/traces/explore`, spec 06 `/logs/explore`, spec 07
`/traces/map`, spec 04 `/metrics/explorer`. Skip any page that hasn't landed and list it in the
PR description.

Steps:
1. New `templates/_svctag_scope.html`: a GET form with an `env` `<select>` (`All` = no param, then
   the `svcTagEnvValues` list, `none` labelled "none (untagged)") and a `version` text input. Hidden
   inputs keep every other current param. The handler passes them in as a precomputed list.
2. Each page: `sc, msg := parseSvcTagScope(r)`, then AND `sc.conds(<its map column>)` into every
   query of the page. Traces use `ResourceAttributes`; logs use `LogAttributes`; the metrics
   explorer uses `Attributes`, raw tables only. When the metrics window needs the 1 m rollup,
   or spec 02 PR B hasn't landed, disable the selector with a one-line note. Every link the page
   builds goes through `sc.keep`.
3. `/traces/map`: apply the scope to the child (left) side of the join only. Parents are found
   by id, so callers from another env still show. Note it in the page help.
4. Links to the captured `/traces`, `/logs`, `/errors` carry service and window only. When a
   scope is set, show a muted "(all envs)" next to them. Don't add `env` handling to those
   handlers (spec §7).

Tests: FakeDB per page with and without a scope. Without one, assert the SQL text is
**unchanged** from before this PR (copy the existing expected strings). With one, assert the
added condition and args, and that all built links keep `env`/`version`. Test the page-level
`?`-count. chdb: one page per signal returns only the scoped rows.

---

## PR 3 — deployment tracking on the service page

Goal: spec §4–§5. Needs spec 03 PR 1 (`handlers_services.go`, `templates/service.html`).

Steps:
1. Extract `errorGroupTypeSQL` from `handleViewErrors` (`handlers_pages.go:3045`) as a package
   const. First add a test that asserts the full grouped probe SQL string, then extract and
   keep the test green.
2. Builders for V1, V2, V3 and the optional registry query, each returning `(sql, args)`.
   Replace spec 03's window-only versions query with V1.
3. Pure `versionHistory(v1Rows, v2Rows, to, stepS)` implementing spec §4 (order, previous,
   new error types, new endpoints, active, untagged %, display rows capped at 20, `≈`/`≥500`
   markers). Keep all logic here, not in the template.
4. `templates/service.html` (service mode, not the endpoint block): the versions table (spec §5.3, shown when the lookback has
   ≥ 2 tagged versions), the two by-version charts, and `markLine` deploy markers on every
   chart (skip the oldest version; registry markers dashed). Add help text with the SOBS
   definitions and the "not necessarily introduced by this version" caveat (spec §4).
5. Error-type links go to `/logs/explore` only if spec 06 PR 2 is on `main`. Otherwise show
   plain text.

Tests: the nine `versionHistory` vectors of spec §8 as a table test; FakeDB for the service page
(the V1–V3 SQL and args, V1 error → message and HTTP 200, V3 skipped when there are no tagged
versions, the registry query only with matching apps). chdb: the spec §8 seed; assert v2's
new types = `{keyerror}`, the `SETTINGS` clauses parse, and the registry `FINAL` alias parses.

Manual check: send spans for one service with `service.version` 1.0, then 1.1 with a new
exception type, and open `/traces/services?service=<svc>`. The table, markers and charts show,
and 1.1 lists the new type.

---

## PR 4 — version comparison page

Goal: spec §6. `GET /traces/services/compare?service=&a=&b=[&env=][&to_ts=]`, endpoint
`view_traces` for the nav, registered as `view_service_compare`. `to_ts` anchors the 30-day
lookback (default now). The service page's Compare link passes its own `to`, so both pages agree
on "previous".

Steps:
1. Reuse V1 and V2 from PR 3 (don't copy them). Add the V4 builder.
2. Defaults: `b` = newest tagged version, `a` = previous(b). Unknown or equal → message plus
   two version `<select>`s.
3. Sections: summary (life stats, req/s over each version's time active, floored at 60 s), the
   error types lists (new, no longer seen, both), and the endpoints table with `% change`,
   `new`/`gone`, and the `csort` allowlist.
4. In the service page's versions table, link the Compare column here
   (`a=prev&b=this&to_ts=<to>`).

Tests: FakeDB for default a/b, the unknown-version message, `% change` with A = 0 and the
`gone` endpoint, `csort` allowlist rejection; 405 on POST. chdb: V4 runs on the PR 3 seed.
