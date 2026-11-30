# Prompt 01 — Built-in alert evaluator + metric/log/APM monitors

The spec ships in **separate PRs**. Use the Phase A prompt first, merge it, then run the Phase B
prompt. Each prompt goes into a fresh coding-agent session at the repo root.

---

## Prompt — Phase A (evaluator loop, no golden re-capture)

You are implementing **Phase A only** of
`docs/observability-specs/specs/01_alert_evaluator_and_monitor_types.md` in the SOBS repo (Go server
in `go/cmd/sobs`, embedded chDB). Read the spec's "Why" and "Phase A" sections first. They are
the source of truth.

**Goal:** notification rules evaluate on their own every `SOBS_NOTIFICATION_CHECK_INTERVAL_S`
seconds (default 60, `0` = off). No external cron is needed, and `POST /api/notifications/check`
behaves byte-identically.

**Hard constraints:**
- **No captured output may change.** `go/goldenreplay` byte-diffs every route against
  `go/testdata/golden.tar.gz`. `/api/notifications/check` has six captured cases. Don't edit
  `templates/` in this PR (`settings_notifications.html` and `/settings/help/notifications`
  are captured; their copy fix belongs to Phase B). If `TestGoldenCorpus` needs a re-capture,
  you changed something you shouldn't have.
- The loop must not run under `cfg.Parity`. `startBackgroundWorkers` already returns early
  there, so start the loop from it and nowhere else.
- No new dependencies. Coverage floor `go/COVERAGE_FLOOR` (85.0 %) must hold. Tests use
  `storetest.FakeDB` (see any `*_test.go` in `go/cmd/sobs`). Never `time.Sleep` in tests.
- Locate code by function name: `handleApiNotificationsCheck`, `checkNotificationRule`
  (`notif_check.go`), `startBackgroundWorkers`, `rawWindowCopyLoop` (`background_tasks.go`),
  `loadConfig` (`main.go`).

**Steps:**
1. Extract `runNotificationCheck() *jsonenc.Object` from the handler body (spec A.1). Add
   package-level `notifCheckMu sync.Mutex`. The handler uses `Lock`, the loop uses `TryLock`
   and skips the tick (spec A.2).
2. Add `NotifCheckIntervalS` to `config` / `loadConfig`, with parsing and clamping per spec A.3.
   A bad value never crashes the process.
3. Add `notificationCheckLoop()` modeled on `rawWindowCopyLoop`: sleep first, recover per tick,
   log only on fire or on a slow tick. Start it from `startBackgroundWorkers` when the interval
   is > 0, and log the startup line.
4. README notifications section: rules now evaluate automatically. Agent-rule triggers also
   run every tick. `SOBS_NOTIFICATION_CHECK_INTERVAL_S=0` restores the old manual behaviour.
   README is not captured.
5. Tests from spec A.6.
6. Verify, from `go/`: `go vet ./... && go test ./...`; then, with libchdb,
   `go test -tags chdb -run TestGoldenCorpus ./goldenreplay/...` must pass **without**
   re-capture, and the coverage gate must pass (`CONTRIBUTING.md` "Coverage floor").
   libchdb is a Linux `.so` (pin in `versions.env` / `go/CHDB_PIN.md`). If you can't run it
   locally, use the local-only `Dockerfile.capture` image (native arm64, see its header) or
   CI, and say which in the PR.
7. Manual check (spec "Acceptance A"): run the binary with a webhook channel pointing at a local
   `nc -l`/`python3 -m http.server`-style receiver and one `signal` rule with threshold 0 on
   `logs/log_volume`. Send a few OTLP logs and confirm a POST arrives within 2 intervals. Stop
   every process you started.

**PR description must include:** the tick duration you measured (spec A.5), the behaviour-change
note from A.4, and the test commands with their results.

---

## Prompt — Phase B (metric / log / apm condition types, one re-capture)

You are implementing **Phase B** of
`docs/observability-specs/specs/01_alert_evaluator_and_monitor_types.md`. Phase A has already merged
(`runNotificationCheck` and the loop exist). Read the spec's Phase B sections first.

**Goal:** notification rules support three new condition types:
- `metric`: threshold on any OTel metric, with avg/min/max/sum/last/rate.
- `log`: count of logs matching service / levels / body text / attribute.
- `apm`: request_count / error_rate / p50/p95/p99 latency on a service's entry spans,
  optionally one endpoint.

All three are editable in Settings → Notifications and included in notification summaries.

**Hard constraints:**
- **Touch every place in the spec's B.1 table.** The trap: `normalizeNotificationConditionObj`
  (`notif_check.go`) and `normalizeNotificationCondition` (`fix_pages_settings.go`) coerce any
  unknown type to `signal`. A missed branch silently re-types the condition, and it never
  fires. Write the normalizer round-trip tests **before** wiring the UI.
- **SQL is parameterized only** (`?` placeholders, as in `evaluateTagCondition`). User strings
  (metric names, attribute keys, regexes, span names) never get concatenated into SQL. Map key
  lookups use `Attributes[?]` / `LogAttributes[?]` with the key as a parameter. Validate
  `body_regex` with `compileUserRegex` at save time.
- Existing `signal`/`tag` behaviour, stored JSON and summaries stay byte-identical. The
  `/api/notifications/check` captured responses must not change.
- **Golden corpus:** exactly one intentional re-capture, expected to touch
  `get__settings_notifications`, `get__settings_help_notifications`, and possibly
  rule-POST redirect cases. Explain any other changed route in the PR, or revert it. Don't
  touch `templates/base.html`.
- Use `entrySpanPredicate` exactly as defined in spec B.3 (root CLIENT spans excluded). Specs 03
  and 07 reuse it. If `go/cmd/sobs/apm_sql.go` already defines it (spec 03 landed first), reuse
  it; otherwise create it there, not inline.
- **`apm` depends on T18** (span-kind ingest fix). Check `ingestOTLPTraces` in
  `otlp_ingest.go`: if `SpanKind` still comes from the `span.kind` attribute instead of the
  OTLP `kind` field, T18 hasn't landed. Then follow spec B.3's prerequisite note: ship
  `metric` + `log`, and either hold `apm` or ship it with the UI warning and a test pinning
  the root-only behaviour. Say which in the PR.
- **SQL must execute, not just match text.** The chdb-tagged execution test in spec B.6 is
  mandatory, including the `Dockerfile.ci` line that makes CI run it.
- No new dependencies. Coverage floor must hold.

**Steps:**
1. Normalizers (both) + their tests for `metric`, `log`, `apm` (key order per spec B.2).
2. `evaluateMetricCondition`, `evaluateLogCondition`, `evaluateAPMCondition` per spec B.3, plus
   FakeDB tests asserting SQL + params for each optional filter. Then dispatch from
   `evaluateNotificationCondition`.
3. Summaries per spec B.4, with tests.
4. Form parsing in `buildNotificationConditions`: add the new positional arrays to the
   `rowCount` loop, validate required fields, flash on bad regex. Add a mixed-row test.
5. UI: `condition_types` in `handleViewNotifications`; field groups + `toggleConditionType`
   in `templates/settings_notifications.html`, following the `.tag-condition-fields` d-none
   pattern so every row emits every field; rule badges (`:598-601`). Copy changes at `:197`,
   `:734` and `/settings/help/notifications` per spec B.1 last row.
6. chdb execution test (spec B.6): seed a few rows per type and assert each evaluator returns
   the expected value (e.g. cumulative 60 → 120 over 1 min → rate 1.0). Extend spec 00's
   harness, or create it, and make sure `Dockerfile.ci` runs it.
7. Verify from `go/`: `go vet ./... && go test ./...`; with libchdb, the execution test, then
   the re-capture
   (`SOBS_GOLDEN_CAPTURE=1 go test -tags chdb -run TestCaptureGolden -v ./goldenreplay/...`),
   then `TestGoldenCorpus`, then the coverage gate. If libchdb isn't available locally, use the
   `Dockerfile.capture` image or CI. Never hand-edit `golden.tar.gz`.
8. Manual check (spec "Acceptance B"): create one rule per new type in the UI, re-open the edit
   form, and confirm the values round-trip. Seed data above and below threshold and confirm
   fire/no-fire through the Phase A loop or `POST /api/notifications/check`. Stop every
   process you started.

**PR description must include:** the list of re-captured routes, the test commands with their
results, and a screenshot or description of the condition editor for each new type.

Phase C (alert state + recovery) is optional. Only start it if the spec's Phase C section is
explicitly requested.
