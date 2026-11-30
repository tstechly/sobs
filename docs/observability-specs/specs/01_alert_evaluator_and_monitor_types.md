# Spec 01 — Built-in alert evaluator + metric / log / APM monitor types

Gap rows: **A1**, **A2**, **L11**, **T15**; **A3** as optional phase C
([03_GAP_MATRIX.md](../03_GAP_MATRIX.md)). Priority P0. Prompt:
[prompts/01_alert_evaluator_and_monitor_types.md](../prompts/01_alert_evaluator_and_monitor_types.md).

| Phase | Ships | Effort | Touch | Golden re-capture |
|---|---|---|---|---|
| A | Rules evaluate on their own every N s | S | `add` | **none** |
| B | Condition types `metric`, `log`, `apm` + UI + copy fixes | M | `mod` | **one** |
| C (optional) | Alert state OK/ALERT, recovery notification | M | `add` + `mod` | batch with B if both land together |

Each phase is its own PR. Phase A can merge on its own and fixes the worst gap: alerts never
fire unless something external polls.

## Why

The basic monitor types are metric threshold, log query count, and APM metrics/trace
query ([01 §C5, §B8, §A9](../01_REQUIREMENTS.md)). Monitors must evaluate on the server's
own schedule, so users never schedule them. That is standard product behaviour. SOBS today:

- **No scheduler.** Rules run only when something calls `POST /api/notifications/check`
  (`handleApiNotificationsCheck`, `go/cmd/sobs/notif_check.go:473`). `startBackgroundWorkers`
  (`background_tasks.go:26-33`) starts the raw-window copy, the CVE scanner and GitHub health,
  and nothing else. No CronJob ships in `k8s/` or in the compose files. The settings page
  says so: "call this endpoint periodically with a scheduler or cron job"
  (`templates/settings_notifications.html:197,734`). A stock install never alerts. The same
  endpoint also runs `evaluateAgentRuleTriggers()`, so automatic agent runs never happen either.
- **Two condition types only** (`notificationConditionTypes`, `handlers_forms.go:541`):
  - `signal`: avg of a fixed derived signal over 1–60 min from `v_derived_signals_1m`
    (`evaluateSignalCondition`, `notif_check.go:200`). Per service only. There is no raw OTel
    metric, no per-endpoint latency, and no arbitrary log query.
  - `tag`: count of tagged records (`evaluateTagCondition`, `notif_check.go:228`). The user
    needs an ingest tag rule first.

## Non-goals

- No new notification channels. No escalation policies. No per-group multi-alert (A5, P2).
  No mute/downtime (A7, P2). No change monitor (A4, P2).
- No query language for log conditions yet. Spec 05 PR 1 builds the `key:value` compiler and
  spec 06 PR 1 adds `logKVProfile`; this spec reserves a `query` field for it (see B.2). Once
  both land, compile `query` with `compileKV(query, logKVProfile)` at save time (reject on error),
  store the text, recompile on each tick, and AND the fragment into the `log` SQL (B.3). Spec 06
  §2.5: `pattern:` terms are allowed, and `logFingerprintSQL` is pinned as a stable contract.
  The `log` condition counts **stored** logs, so it doesn't see logs dropped by spec 09's
  exclusion filters. To alert on excluded traffic, define a spec 09 log metric and use the
  `metric` condition (its delta rows go through `counterRateSQL`'s delta branch).
- No histogram percentile aggregation for `metric` conditions. Spec 02 needs to merge buckets
  first. `apm` conditions cover latency percentiles from raw spans.

## Phase A — built-in evaluator (no captured output changes)

### A.1 Extract the tick

Move the body of `handleApiNotificationsCheck` (`notif_check.go:473-498`) into:

```go
// runNotificationCheck evaluates every rule once (+ agent-rule triggers) and returns the
// exact object the HTTP handler used to build. Serialized by notifCheckMu.
func (s *server) runNotificationCheck() *jsonenc.Object
```

The handler becomes `notifCheckMu.Lock(); defer notifCheckMu.Unlock(); writeJSON(w, 200, s.runNotificationCheck())`.
**The response bytes must not change.** Six captured cases cover this route
(`post__api_notifications_check*`, `go/testdata/manifest.json:6123-6190`).

### A.2 Serialize

`var notifCheckMu sync.Mutex` (package level, next to the function). It is needed because
`checkNotificationRule` reads `LastFiredAt`, dispatches, then writes `LastFiredAt`
(`notif_check.go:368-445`). If the loop and an external cron (existing deployments may keep
theirs) overlap, both pass the cooldown check and the alert is sent twice.
- HTTP handler: `Lock()` (it must still return results).
- Loop: `TryLock()`. If it fails, skip this tick and do not queue.

### A.3 Loop + knob

- `config.NotifCheckIntervalS int` in `loadConfig` (`main.go:91`), read from
  `SOBS_NOTIFICATION_CHECK_INTERVAL_S`. Default **60**. `0` disables the loop. Values from
  1 to 9 are clamped to 10. A non-integer value logs a warning and uses the default. Don't
  crash: `metrics_retention.go:72` shows what crashing on bad env costs.
- `func (s *server) notificationCheckLoop()` in `background_tasks.go`. Sleep the interval
  first, then tick forever. Each tick uses `defer recover()`, like `rawWindowCopyLoop`. Log
  one line only when `fired > 0` or the tick took longer than interval/2 (rule count +
  duration). Nothing is logged on a quiet tick.
- Start it from `startBackgroundWorkers` when the interval is > 0. That function already
  returns early under `cfg.Parity`, so the golden replay never runs the loop. Keep it that way.
- Startup log line: `notifications: evaluating rules every 60s (SOBS_NOTIFICATION_CHECK_INTERVAL_S)`.

### A.4 Behaviour change to call out in release notes / README

Two behaviours change for existing installs:
- **Rules start firing on their own after upgrade.** Before, only an external poller fired them.
- **`evaluateAgentRuleTriggers()` also runs every tick.** When AI and agent rules are
  configured, automatic agent runs (e.g. GitHub issue creation) start without a manual call.

Agent runs are bounded: AI must be configured (`ai.endpoint_url` + `ai.model`), the agent rule
must be enabled, and each rule is rate-limited by `rateLimitMinutes` (default 60 when 0),
measured from `max(CreatedAt)` in `sobs_agent_runs` (`evaluateAgentRuleTriggers`,
`notif_agent.go:255-267`; `agentRuleLastRunTs`, `agent_flow.go:48`). **Check during
implementation** that a *failed* `runAgentRuleInstance` still writes a `sobs_agent_runs` row.
If it doesn't, a failing rule retries every tick (one LLM call per minute). In that case
record the failure row, or skip agent triggers in the loop until it is fixed.

`SOBS_NOTIFICATION_CHECK_INTERVAL_S=0` restores the old behaviour. Document this in `README.md`
(notifications section) and in `docs/` release notes if the repo keeps them. Don't change
`settings_notifications.html` or `/settings/help/notifications` in phase A: both are captured.
The copy fix goes into phase B's re-capture.

### A.5 Cost guard

Each tick runs one query per condition. `signal` conditions read `v_derived_signals_1m`, a
non-materialized view over the raw tables (`schema.sql:354-510`). Measure one tick with ~20
signal rules on a realistic store, using the duration log from A.3, and record the number in
the PR description. If a tick takes more than 5 s, file a follow-up to rewrite
`evaluateSignalCondition` against raw tables with a `Timestamp` bound. Don't do the rewrite in
phase A, because `signal` output feeds the captured check responses.

### A.6 Tests (FakeDB, no chDB)

- `runNotificationCheck` returns the same object the handler wrote before. The existing
  handler tests should pass unchanged. Don't edit their expectations.
- Interval parsing table: unset→60, `0`→disabled, `5`→10, `abc`→60.
- The loop's tick function skips when the mutex is held. Test it by calling the tick body
  directly with a pre-locked mutex. Never sleep in tests.

## Phase B — `metric`, `log`, `apm` condition types (one re-capture)

### B.1 Every place a condition type lives — all must change together

| Place | What to do |
|---|---|
| `notificationConditionTypes` (`handlers_forms.go:541`) | add `metric`, `log`, `apm` |
| `buildNotificationConditions` (`handlers_forms.go:818`) | parse the new positional form arrays. Add them to the `rowCount` max loop. Validate required fields per type (table below). Skip incomplete rows the same way the existing types do. Flash-redirect on invalid regex, as tag-regex does. |
| `normalizeNotificationConditionObj` (`notif_check.go:39`) — check path, ordered `jsonenc.Object` | **Trap: it currently turns any non-`tag` type into `signal`.** A missed branch means the condition is silently re-typed and never fires. Add one branch per new type, with keys in the order of the B.2 shapes. |
| `normalizeNotificationCondition` (`fix_pages_settings.go:135`) — display path, `map[string]any` | same branches. Same trap: verify its fallback. |
| `evaluateNotificationCondition` (`notif_check.go:191`) | dispatch to `evaluateMetricCondition`, `evaluateLogCondition`, `evaluateAPMCondition`. |
| `buildNotificationPayload` summaries (`notif_check.go:308-348`) | one summary format per type (B.4). |
| `condition_types` in `handleViewNotifications` data (`handlers_pages.go:991`) | `[]any{"signal","tag","metric","log","apm"}`. **Captured** (`condition_types \| tojson`, `settings_notifications.html:776`). |
| `templates/settings_notifications.html` rule badges (`:598-601`) and `addConditionRow` / `toggleConditionType` JS (`:829-1065`) | one field group per type, using the existing `.signal-condition-fields` / `.tag-condition-fields` d-none pattern. Every row still emits every field, so the positional arrays stay aligned. Show `cond_service` for `signal`, `metric`, `log`, `apm`. |
| Copy: `settings_notifications.html:197,734`, `/settings/help/notifications` | "Rules are evaluated automatically every N s (`SOBS_NOTIFICATION_CHECK_INTERVAL_S`). `POST /api/notifications/check` forces an immediate evaluation." |

Shared fields reuse the existing arrays: `cond_service`, `cond_comparator`, `cond_threshold`,
`cond_window_minutes`. Window clamp stays 1–60 min.

### B.2 Condition shapes (stored `ConditionsJson`, key order = insertion order)

```jsonc
// metric — threshold on any raw OTel gauge/sum/histogram-mean series
{"type":"metric","metric_name":"http.server.request.duration","service":"api",
 "attr_key":"http.route","attr_value":"/checkout",
 "aggregation":"avg",            // avg | min | max | sum | last | rate
 "comparator":"gt","threshold":0.5,"window_minutes":5}

// log — count of matching log records in the window
{"type":"log","service":"api",
 "levels":"ERROR,FATAL",         // comma list matched against SeverityText (same predicate as /logs)
 "body_contains":"timeout",      // case-insensitive substring; OR use body_regex (RE2), not both
 "body_regex":"",
 "attr_key":"","attr_value":"",  // LogAttributes[key] = value
 "query":"",                     // reserved: compileKV(query, logKVProfile), spec 05 PR 1 + spec 06 PR 1; ignored until both land
 "comparator":"gt","threshold":10,"window_minutes":5}

// apm — RED on entry spans of one service, optionally one endpoint
{"type":"apm","service":"api",   // required
 "span_name":"GET /checkout",    // optional; exact SpanName match
 "stat":"p95_ms",                // request_count | error_rate | p50_ms | p95_ms | p99_ms
 "min_samples":10,               // below this, the condition is "no data" -> not fired
 "comparator":"gt","threshold":300,"window_minutes":5}
```

Required: `metric` → `metric_name`. `log` → none (an empty filter counts all logs, which is a
valid "volume" monitor). `apm` → `service`, `stat`. `threshold` is stored as float64 so it
renders `0.0`, matching existing conditions.

### B.3 Evaluation SQL (parameterized only, no string interpolation of user values)

Every query bounds time on the table's partition key so it prunes.

**metric**

```sql
-- avg | min | max | sum | last  — gauge + sum + histogram-mean in one pass
SELECT <agg_expr> AS result FROM (
  SELECT TimeUnix AS ts, Value AS pv
    FROM otel_metrics_gauge
   WHERE TimeUnixMs >= now() - INTERVAL ? MINUTE AND MetricName = ? [AND ServiceName = ?] [AND Attributes[?] = ?]
  UNION ALL
  SELECT TimeUnix, Value FROM otel_metrics_sum WHERE <same>
  UNION ALL
  SELECT TimeUnix, if(Count = 0, 0.0, Sum / toFloat64(Count)) FROM otel_metrics_histogram WHERE <same>
)
HAVING count() >= 1
```

`avg|min|max|sum` → `avg(pv)|min(pv)|max(pv)|sum(pv)`. `last` → `argMax(pv, ts)`. The inner
column is named `pv`, not `v`, so it can't collide with the outer alias. ClickHouse resolves
aliases before columns, and an outer `… AS v` over an inner `v` produces confusing errors.

```sql
-- rate (per second, counters only) — otel_metrics_sum only, per series then summed
SELECT sum(series_rate) AS result FROM (
  SELECT AttrFingerprint,
         if(any(AggregationTemporality) = 1,                         -- delta
            sum(Value),
            greatest(0, argMax(Value, TimeUnix) - argMin(Value, TimeUnix))  -- cumulative (2)
         ) / (? * 60) AS series_rate                                 -- window_minutes
    FROM otel_metrics_sum
   WHERE TimeUnixMs >= now() - INTERVAL ? MINUTE AND MetricName = ? AND IsMonotonic = 1
         [AND ServiceName = ?] [AND Attributes[?] = ?]
   GROUP BY AttrFingerprint
)
HAVING count() >= 1
```

`// ponytail: counter resets inside the window under-count; per-point delta via lagInFrame if it matters.`

> **Superseded once spec 02 PR B lands.** This sketch groups by `AttrFingerprint`, which
> covers data-point attributes only. Two pods with identical data-point attributes share a
> fingerprint, so their cumulative values interleave and `argMax − argMin` is meaningless.
> Use `counterRateSQL` (`go/cmd/sobs/metrics_query.go`, spec 02 §B5) instead. It partitions
> per instance on the full `Attributes` hash and handles resets. Call it with
> `rateQuery{From: floor(now − window, 60 s), To: floor(now, 60 s), StepS: 60, Space: "sum", …}`
> (signature amended for spec 04's explorer; flooring keeps a partial last minute from
> under-reporting delta-temporality counters), then reduce its per-bucket output over the window
> with `avg(value)`. If spec 01 phase B ships first, keep this sketch
> but add the spec 02 two-pod vector to the tests as a known failure (`t.Skip` with a link to
> spec 02).
`rate` on a gauge-only or non-monotonic metric returns no rows → not fired. The UI hint says
"counters only".
- Resource attributes are not stored on metrics yet (gap M2, spec 02). `attr_key` matches
  data-point `Attributes` only. Say so in the UI hint. Spec 02 PR B merges resource and scope
  attributes (except `service.name`) into `Attributes`. After that, drop the hint; no SQL
  change is needed.

**log**

```sql
SELECT count() AS v FROM otel_logs
 WHERE TimestampTime >= now() - INTERVAL ? MINUTE
   [AND ServiceName = ?]
   [AND SeverityText IN (?, …)]
   [AND positionCaseInsensitive(Body, ?) > 0]   -- body_contains
   [AND match(Body, ?)]                         -- body_regex, validated with compileUserRegex at save
   [AND LogAttributes[?] = ?]
```

Note: ERROR-status spans also land in `otel_logs` as synthetic `exception` rows
(`ingestOTLPTraces`, `otlp_ingest.go:380-405`). A `levels: ERROR` monitor counts them. That
matches what `/logs` shows, so it is intended. Mention it in the help text.

**apm** — entry spans.

> **Prerequisite: T18** (span-kind ingest fix, first PR of `specs/02_otlp_ingest_fidelity.md`).
> Today `SpanKind` is almost always `INTERNAL`, so the predicate below matches only **root**
> spans. A service that is only ever called by other services (a non-empty `ParentSpanId` on
> every span) has `n = 0`, and its `apm` rule never fires. There is no error. Ship the `metric`
> and `log` types without waiting. Merge the `apm` type only after T18, or ship it with a
> visible UI warning ("downstream services need SDK span kind, pending T18") and a test that
> pins the current root-only behaviour.

Define the predicate once and reuse it in specs 03 and 07:

```go
// entrySpanPredicate selects spans that represent a request entering a service.
// ponytail: SpanKind is currently derived from a "span.kind" attribute, not the OTLP kind
// field (gap T18), so ParentSpanId='' (root spans) carries most of the weight until T18 lands.
// Root CLIENT spans are excluded: /v1/ai and the AI helper write parentless CLIENT spans
// (handlers_v1_ingest.go:209-211, ai_llm.go:96) that are outbound calls, not requests.
const entrySpanPredicate = "(SpanKind IN ('SERVER','CONSUMER') OR (ParentSpanId = '' AND SpanKind != 'CLIENT'))"
```

(Amended in iteration 4 while writing spec 03, which shares this constant. Whichever spec lands
first creates it in `go/cmd/sobs/apm_sql.go`; the other reuses it.)

```sql
SELECT count() AS n,
       countIf(StatusCode = 'STATUS_CODE_ERROR') / greatest(count(), 1) AS error_rate,
       quantile(0.50)(Duration) / 1e6 AS p50_ms,
       quantile(0.95)(Duration) / 1e6 AS p95_ms,
       quantile(0.99)(Duration) / 1e6 AS p99_ms
  FROM otel_traces
 WHERE Timestamp >= now() - INTERVAL ? MINUTE AND ServiceName = ? AND <entrySpanPredicate> [AND SpanName = ?]
```

`request_count` → `n`. If `n < min_samples` → not fired, value 0. `error_rate` is a 0–1 ratio,
consistent with the derived signal `trace_error_ratio`. The UI threshold hint says "0.05 = 5 %".

### B.4 Notification summaries (`buildNotificationPayload`)

```
metric avg(http.server.request.duration) [api] {http.route=/checkout} > 0.5 (value=0.73)
log count [api] levels=ERROR,FATAL "timeout" > 10.0 (value=14)
apm p95_ms [api] GET /checkout > 300.0 (value=412.5)
```

Existing `signal`/`tag` summaries must stay byte-identical. They appear in captured check
responses.

### B.5 Golden corpus

Re-capture once. Expected changed routes:
- `get__settings_notifications` (`condition_types` JSON, copy, JS)
- `get__settings_help_notifications` (copy)
- any `/settings/notifications/rules` POST case whose redirect/flash depends on type validation.

Find them with the replay diff. `/api/notifications/check` responses must **not** change: the
corpus data is frozen in the past, so no `now()`-windowed condition matches.

### B.6 Tests

- FakeDB: per type, assert the SQL text + params produced for a representative condition
  (each optional filter on/off) and the `compareThreshold` result for a stubbed value.
- `normalizeNotificationConditionObj` / `normalizeNotificationCondition` round-trip for each
  new type: key order, and type **not** coerced to `signal`.
- `buildNotificationConditions`: mixed rows (signal + tag + metric + log + apm) in one POST
  stay aligned; invalid `body_regex` flashes; `metric` without `metric_name` is skipped.
- **chdb-tagged execution test (mandatory).** FakeDB tests that only check SQL text are how
  X3 shipped. Every new evaluator's SQL, including `rate` and every optional filter, must run
  on a real schema with a few seeded rows, and the test must assert the returned value (e.g.
  two cumulative points 60 → 120 over a 1-min window → rate 1.0). Extend spec 00's
  `TestBuilderSQLExecutes` harness if it exists. Otherwise create it per spec 00's Tests
  section, **including the `Dockerfile.ci` line**, or it never runs in CI.

## Phase C (optional) — alert state + recovery (A3)

Add it only if B is merged and time remains.
- **Zero-DDL state store** (amended in the roadmap pass; gap X5). A new table would never reach
  existing installs: `ensureSchema` (`schema.go:16-31`) applies `schema.sql` only when
  `otel_logs` is missing, so the upsert would fail on every upgraded store. Store state in
  `sobs_app_settings` (`ReplacingMergeTree(UpdatedAt) ORDER BY Key`, `schema.sql:742`) instead:
  key `alerts.state.<RuleId>`, value JSON `{"state","since","last_value"}`, written with
  `writeAppSetting` (`handlers_forms.go:21`).
  - Absent key = OK. Write **only on a transition** (OK→ALERT, ALERT→OK), never per tick, so
    an idle install writes nothing (the replay's frozen-in-the-past data never transitions).
  - Load all states lazily on the **first tick** (from the A.3 loop or `POST
    /api/notifications/check`, whichever runs first; the loop can be switched off) with a direct
    `s.db.Execute("SELECT Key, Value FROM sobs_app_settings FINAL WHERE startsWith(Key, ?) AND
    Value != ''", "alerts.state.")` and check `err` (not `appSetting`, which turns a DB error
    into "absent"; spec 09 §3.4). `Value != ''` skips `delAppSetting` tombstones. Keep the map
    in memory under the A.2 serialization. On a load error, log it, treat every rule as OK
    (worst case: one duplicate fire, same as today) and retry on the next tick. Skip an
    unparsable value with a log line; never fail the tick.
  - Deleting a rule tombstones its key with `delAppSetting`.
  - Unexecuted design: the chdb test must cover write → reload → tombstone.
- In `checkNotificationRule`, after evaluation:
  - OK→ALERT: fire (existing path, cooldown applies to re-notify while still ALERT).
  - ALERT→OK: send a recovery message "`[SOBS] Rule '<name>' recovered`" to the same channels,
    log it with `Status='recovered'`, and don't touch `LastFiredAt`.
  - On a transition, update the in-memory map and write the state key.
- `/settings/notifications`: add a state badge per rule (captured → re-capture; batch with B).
- The check response JSON stays unchanged: no new keys.

## Acceptance

- **A:** on a fresh container with one `signal` rule whose threshold is crossed, a webhook
  receives a POST within 2× the interval, and nothing called `/api/notifications/check`.
  With `SOBS_NOTIFICATION_CHECK_INTERVAL_S=0` it does not. The golden corpus passes with
  **no** re-capture.
- **B:** each of the three example conditions in B.2 fires against seeded data (manual or chdb
  test) and does not fire when the data is below threshold. The UI round-trips them (create →
  edit form shows the same values). One re-capture; check responses unchanged. `apm` case
  includes a **downstream** service (every span has a parent, with OTLP `kind = SERVER`): it
  fires after T18. If T18 hasn't landed, the documented warning shows instead.
- **C:** a rule crossing back below threshold sends exactly one recovery message.
- Coverage ≥ `go/COVERAGE_FLOOR` after each phase.
