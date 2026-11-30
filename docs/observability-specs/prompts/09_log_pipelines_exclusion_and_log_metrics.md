# Prompt 09 — Log pipelines, exclusion filters and log-based metrics

Five PRs, one prompt each. Copy the **Common** block plus **exactly one** PR block into a fresh
coding-agent session at the repo root. Order: PR 1 (any time), PR 2 (after spec 05 PR 1 and
spec 06 PR 1), PR 3, then PR 4 and PR 5 in either order. The `/settings` link (spec PR 6) is
**not** part of these. It goes into the batched re-capture PR in spec 03 §9.

---

## Common (copy with every PR block)

You are implementing part of `docs/observability-specs/specs/09_log_pipelines_exclusion_and_log_metrics.md`
in the SOBS repo (Go server in `go/cmd/sobs`, embedded chDB, Jinja-subset templates in repo-root
`templates/`). Read the spec first; it is the source of truth. This prompt only adds how to work.

**Hard constraints (read before editing):**
- **Never lose a log.** Ingest fails open (spec §3.3):
  - An invalid stored config compiles to the empty config.
  - A panic inside a pipeline keeps the **original** row.
  - A config load error skips the stage for that batch.
  - The only way a log is not stored is an exclusion filter the user saved.
- **Scope.** Only `ingestOTLPLogs` (`/v1/logs`) gets the stage. Don't touch the span-error rows,
  `/v1/errors`, RUM or `ai_emit.go` writers (spec §2, §3.2).
- **Stage order** exactly as spec §3.1:
  1. pipelines
  2. exclusion
  3. insert, then attribute keys and tag rules on kept rows (skipped when nothing is kept); on a
     write error return as today
  4. log metrics on **all** rows, only after step 3 succeeded (a failed write is retried by the
     client, and observing earlier would double-count)
  5. SSE on all rows
  6. return `len(rows)`
- **Config load.** Read `logs.config` with a direct `s.db.Execute` and check `err` (spec §3.3).
  `appSetting`/`appSettingRaw` swallow errors and would cache a failure as "no config".
- **Golden corpus.** `go/goldenreplay` byte-diffs every captured route against
  `go/testdata/golden.tar.gz`. Change no captured byte:
  - Don't edit existing templates (`base.html`, `settings.html`, `logs.html`, …). Check with
    `git diff --stat main -- templates/`.
  - Don't edit the existing ingest **output** for captured payloads. With no `logs.config` key
    (no fixture has one), rows must be byte-identical and the fast path must not clone.
  - The Settings nav item is highlighted without editing `base.html`: render with endpoint
    `"view_settings"` (spec §6.5). Comment this.
  - Don't add the page to `aiActionPageTemplates` (`ai_helper_context.go`).
- **No DDL.** `ensureSchema` never upgrades existing stores. Config lives in the
  `sobs_app_settings` key `logs.config`. Metrics go into the existing `otel_metrics_sum` /
  `otel_metrics_histogram`.
- **Hot path.** Use stdlib `regexp` only, compiled at config load. **Never** use
  `compileUserRegex` (regexp2, backtracking) in the stage. Don't read the DB per batch: cache
  the compiled config in an `atomic.Pointer` and swap it on save.
- **SQL safety** (preview queries). Every user value is a `?` arg; use `compileKV` output as-is.
  Generated SQL holds no quote characters, because `inlineParams` skips `?` inside quotes.
  Assert `strings.Count(sql, "?") == len(args)`.
- **`url_for`.** Don't edit `urlmap_gen.go`. Add `view_logs_settings` in
  `go/cmd/sobs/urlmap_native.go`'s `init()` (create the file if spec 03 hasn't).
- **Method guard.** The new paths aren't in `rawRouteAllow`. Return 405 with the right `Allow`
  header for other methods.
- **Output masking.** Preview output goes through the template `mask` filter. Attribute maps
  must be `*jsonenc.Object` (sorted keys) and lists `[]any`, because `maskPayloadJSON` replaces Go
  maps with the mask string.
- **No new Go modules, JS files or CSS frameworks.**
- **Coverage floor** `go/COVERAGE_FLOOR` (85.0 %): unit and FakeDB tests alone must cover the
  new code. chdb tests are extra and each needs its own `Dockerfile.ci` line, because CI runs
  chdb tests only for `./goldenreplay/...`.

**Verification (every PR), from `go/`:**
- `gofmt -l ./cmd/sobs` prints nothing; `go vet ./... && go test ./...` passes
- with libchdb: `CHDB_LIB_PATH=… go test -tags chdb -run '<your chdb tests>' ./cmd/sobs/`
- replay must pass **without** re-capture:
  `CHDB_LIB_PATH=… go test -tags chdb -run TestGoldenCorpus ./goldenreplay/...`
- the coverage gate as in `CONTRIBUTING.md` "Coverage floor"

**No local libchdb?** (Linux `.so`, see `go/CHDB_PIN.md`.) Do everything else and run plain
`go test`. Then run the chdb tests and replay in the local-only `Dockerfile.capture` image or in
CI. If you can't, say so in the PR description and leave the PR as a draft. Never hand-edit
`golden.tar.gz`.

**PR description lists:** new files, the replay result (no re-capture), test commands with
results, which spec sections are done, and every place you deviated from the spec and why
(especially SQL/Go semantic mismatches found by the differential test).

---

## PR 1 — L14 + L17 ingest fallbacks

**Goal:** spec §4.

**Steps:**
1. Read `ingestOTLPLogs` (`grep -n "func (s \*server) ingestOTLPLogs" go/cmd/sobs/otlp_ingest.go`),
   `severityNumber` (`ai_emit.go`) and `otlpInt`.
2. TDD `otlpSeverityNumber` and `severityTextFromNumber` with the spec §4.4 vectors, then the
   two fallbacks inside `ingestOTLPLogs`. Text still wins over number. `SeverityNumber` stays
   `severityNumber(level)`.
3. Ingest tests with FakeDB capturing the `otel_logs` insert: a record with only
   `severityNumber`, one with only `observedTimeUnixNano`, one with neither (timestamp within
   5 s of now), and a protobuf body carrying `severity_number` (build it with the generated
   `logs.pb.go` types, as the existing proto tests do).
4. Replay must be unchanged (spec §4.3 lists why).

## PR 2 — `parseKV` + `matchKV`

**Precondition:** `kvquery.go` exists with `compileKV` and `logKVProfile` (spec 05 PR 1, spec
06 PR 1). If not, stop and say so.

**Goal:** spec §5.

**Steps:**
1. Refactor `compileKV` into `parseKV` + SQL emitter if it isn't already split. Every existing
   `compileKV` test must pass **unchanged**. Commit this refactor separately inside the PR.
2. Add `kvField.Get`, fill it for every `logKVProfile` reserved key (spec §5.1), then add
   `parseKVForIngest` (rejects nil-`Get` fields and `pattern:`) and `matchKV`.
3. Unit test: a table of (query, row, expected bool) covering every row of spec §5.2 and every
   divergence seed in §5.3. The expected values here are your **prediction** of chDB's
   behaviour. Step 4 checks them.
4. `//go:build chdb` differential test `go/cmd/sobs/kvmatch_chdb_test.go`: temp store as in
   `go/internal/store/insert_roundtrip_test.go`, apply `schemaSQL` via `splitSQLStatements`,
   insert the rows, and compare SQL vs Go id sets for every query. On a mismatch, fix **Go** (and
   the unit-test expectation) to match SQL, and list each case in the PR description. Add the
   `Dockerfile.ci` line.
5. A fuzz target with a seed corpus: `matchKV` never panics for any `parseKV`-accepted query.

## PR 3 — Ingest stage, pipelines, `/settings/logs`

**Precondition:** PR 1 and PR 2 merged.

**Goal:** spec §3, §6.

**Steps:**
1. `logs_config.go`:
   - the config structs plus `compileLogsConfig(raw string) (*logsConfigCompiled, []error)`
     with every §3.4 limit and JSON-path errors
   - `s.logsConfig()`: lazy load, cache, no caching on DB error
   - a `swapLogsConfig` used by the save handler
   - strict whole-document validation at save, but **per-item** validation at load: a failing
     item is disabled and listed in the banner, the rest stay live (spec §3.3)
   - only the `pipelines` section is live in this PR; a non-empty `exclusion_filters` or
     `log_metrics` is rejected at save with "not supported yet" until PR 4/5 (spec §3.4)
2. `logs_pipeline.go`: the four processors with the spec §6.3 vectors as table tests
   (`normalizeStatus`, pure `parseLogTime`, the `remap` timestamp range with an injectable
   clock, `json` flatten/limits, `regex`, `remap` targets, `remove` from all three attribute
   maps). Add the no-overwrite rule, `logMeta`, clone-on-first-match and recover-to-original.
   The fuzz target checks the §6.4 invariants.
3. Wire the stage into `ingestOTLPLogs` in spec §3.1 order. Test with FakeDB:
   - empty config: identical inserted rows and zero clones (expose a test counter)
   - a pipeline whose filter depends on an earlier pipeline's output
   - an injected panic keeps the original row
4. `handlers_logs_settings.go` + `templates/settings_logs.html`: GET, POST save (validate the
   whole document, `setAppSetting`, swap the cache, 303 + flash; on errors re-render with 200,
   the submitted text and no save), POST preview (spec §6.6), and 405s. Use only template
   constructs already present in `templates/settings_tags.html`. Handler tests render the real
   template: valid save, invalid save, invalid stored document banner, and a preview that shows a
   masked sensitive key.
5. Manual check: run the server and save a pipeline `{"type":"json"}` for `service:demo`. POST
   to `/v1/logs` one record with body `{"msg":"hi","level":"warn","user":{"id":7}}` and no
   severity. In `/logs` confirm body `hi`, level WARN, and attributes `user.id=7`, `level=warn`.

## PR 4 — Exclusion filters

**Precondition:** PR 3 merged.

**Goal:** spec §7.

**Steps:**
1. Make the `exclusion_filters` section live: first-match rule, `fnv1a64(name|key)` sampling
   with the trace-id key, and per-filter counters on the compiled config.
2. Tests:
   - percent 0 / 50 / 100, with exact counts from the deterministic hash on a fixed corpus
   - trace consistency
   - excluded rows not inserted and not tagged, but still broadcast (assert `sseBroadcast`
     calls) and still observed by log metrics after the write (a stub hook is fine until PR 5)
   - a failed write: nothing observed, nothing broadcast, error returned
   - an all-excluded batch makes no `enqueueWrite`
   - the returned count is unchanged
3. Page section with counters, the §7.4 warnings verbatim in substance, and the §7.5 preview
   (FakeDB test of the SQL, `?` count, link to `/logs/explore`).
4. Manual check: a filter `status:debug` at 100 %; send one DEBUG and one INFO record; only INFO
   appears in `/logs`, both appear in `/tail`, and the counter shows 1 excluded.

## PR 5 — Log-based metrics

**Precondition:** PR 3 merged.

**Goal:** spec §8.

**Steps:**
1. Validation (spec §8.1–§8.2): the name prefix, the group-by rules (`service`, ids, fingerprint
   skip prefixes, duplicate attribute names, sensitive keys via `activeSensitiveKeys` +
   `normalizeSensitiveKey`, `sobs.overflow`), and the bounds. Reset `s.logsCfg` to `nil` in
   `handleMaskingKeysCreate` and `handleMaskingKeysDelete` so a newly sensitive key disables
   only that metric on the next load (test it).
2. Accumulator with an injectable clock: arrival-minute buckets, count and distribution (bucket
   edge `v == bound` → bucket i), the 1000-series cap → overflow series, skipped counter. Build
   `seriesKey` after value truncation and overflow substitution (spec §8.3).
3. `logMetricsFlushLoop` started from `startBackgroundWorkers` (never under parity). It flushes
   closed minutes only through `enqueueWrite` + `insertRowsNormalized`, with row shape and Go
   types exactly as spec §8.5 (copy `ingestOTLPMetrics`). On insert error: log and drop.
4. Tests:
   - one row per series per minute across many observe calls and flush ticks
   - an open minute is not flushed
   - row shape
   - each validation error
5. `//go:build chdb` test: flush two minutes for one series and assert `v_otel_metrics_1m`
   returns the two per-minute counts as `Value`, and that a distribution row lands in
   `otel_metrics_histogram` with the bounds. Add the `Dockerfile.ci` line.
6. Page section (spec §8.7) with links to `/metrics/anomaly?metric=<name>`.
7. Manual check: define `logs.demo.errors` with `status:error`, group by `@http.route`, and send
   ERROR logs for two routes. After the minute closes plus ≤ 10 s, `/metrics/anomaly?metric=logs.demo.errors`
   shows two series.
