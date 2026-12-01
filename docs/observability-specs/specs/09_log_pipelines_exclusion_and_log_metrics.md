# Spec 09 — Log pipelines, exclusion filters and log-based metrics

Gaps: **L8** (parsing pipelines), **L9** (logs → metrics), **L10** (exclusion filters), plus two
small OTLP log ingest defects that the pipeline semantics depend on: **L14** (timestamp fallback)
and **L17** (new: `severityNumber` ignored). Priority P1. Requirements: [01 §B1, §B6, §B7](../01_REQUIREMENTS.md).

| PR | What | Depends on | Golden re-capture | DDL |
|---|---|---|---|---|
| **PR 1** | L14 + L17 fallbacks in `ingestOTLPLogs` | — | **None** (verified, §4.3) | None |
| **PR 2** | `parseKV` + `matchKV`: a Go evaluator for the spec 05 query language, with a chdb differential test against `compileKV` | spec 05 PR 1, spec 06 PR 1 | None (no route) | None |
| **PR 3** | Ingest stage + `logs.config` setting + pipelines (`json`, `regex`, `remap`, `remove`) + `/settings/logs` page with preview | PR 1, PR 2 | None | None |
| **PR 4** | Exclusion filters (percent, trace-consistent sampling, counters, match-rate preview) | PR 3 | None | None |
| **PR 5** | Log-based metrics (count + distribution) → delta rows in `otel_metrics_sum` / `otel_metrics_histogram` | PR 3 | None | None |
| PR 6 | Link to `/settings/logs` from `/settings` | PR 3 | **Yes**, joins spec 03 §9's batch | None |

If time runs short, cut in this order: the PR 3 preview, distribution metrics (PR 5 keeps
counts), the PR 4 preview. Count metrics plus exclusion are the core of L9 and L10.

---

## 1. Requirements coverage

| Requirement | SOBS after this spec | Where |
|---|---|---|
| Ordered pipelines gated by a filter query, ordered processors [B1] | ✅ flat list (no nesting) | PR 3 |
| JSON logs auto-parsed, reserved-attribute preprocessing [B1] | ✅ opt-in `json` processor (not automatic: golden neutrality and cost) | PR 3 |
| Grok parser [B1] | 🟡 `regex` processor: RE2 named groups, no grok macro library | PR 3 |
| Attribute / status / service / message / date / trace-id remappers [B1] | ✅ one `remap` processor with a target | PR 3 |
| Exclude-attribute processor [B1] | ✅ `remove` | PR 3 |
| Category, arithmetic, string builder, lookup, URL, user-agent, GeoIP processors [B1] | ❌ deferred (§11). Categories already exist as tag rules | — |
| Pipeline preview with before/after [B1] | 🟡 over **stored** logs, not live ones (§6.6) | PR 3 |
| Out-of-box integration pipelines [B1] | ❌ deferred; the page ships copy-paste examples | — |
| Exclusion filters with 0–100 % sampling, per log or per attribute value, toggleable [B7] | ✅ percent + enabled; sampling key fixed to trace id, else the record id (§7.2) | PR 4 |
| Excluded logs still reach live tail and log metrics [B7] | ✅ same order (§3.1) | PR 4, PR 5 |
| Trace-id-consistent exclusion sampling [B8] | ✅ | PR 4 |
| Count metric for logs matching a query [B6] | ✅ | PR 5 |
| Distribution over a numeric attribute (count/sum/avg, optional percentiles) [B6] | ✅ explicit-bucket histogram; min/max not stored (the table has no columns) | PR 5 |
| Group-by attributes → metric tags [B6] | ✅ ≤ 4 keys, cardinality cap | PR 5 |
| Computed at ingest from the stream, 10 s granularity, 15-month retention [B6] | 🟡 ingest-time, **1-minute** arrival buckets; raw 48 h, then the 1 m rollup forever (§8.6) | PR 5 |
| Multiple indexes, per-index retention, daily quotas, archives [B7] | ⛔ out of scope (gap L13) | — |

## 2. Current state (facts this design depends on)

- **One OTLP log writer gets the stage.** `ingestOTLPLogs` (`go/cmd/sobs/otlp_ingest.go:232-297`)
  builds row maps, then calls `enqueueWrite`: insert into `otel_logs` (`:269`), record attribute
  keys (`:274-276`), apply tag rules (`:277-278`); after the write it broadcasts every row to
  `/tail` over SSE (`:284-295`) and returns `len(rows)`. Rows are built **outside** the write
  queue, so per-row work there doesn't serialize ingest.
- **Other `otel_logs` writers stay untouched:** synthetic error rows for ERROR spans
  (`otlp_ingest.go:430`), `/v1/errors` (`handlers_v1_ingest.go:282`), RUM error rows (`:479`) and
  the AI helper (`ai_emit.go:97`). The errors pages read those rows; a pipeline or exclusion
  filter that rewrote or dropped them would break those pages.
- **Stored row form.** `LogAttributes = otlpStringifyAttrs(merge(resource, scope, record attrs))`
  (`:261`): string values only, `nil` skipped, booleans as `True`/`False` (`otlp_ingest.go:142`).
  `SeverityText` = upper-cased `severityText`, default `INFO` (`:247`); `SeverityNumber =
  severityNumber(level)` (`ai_emit.go:13`) gives 1/5/9/13/17/21. `Timestamp = nsToISO(timeUnixNano)`
  (`:170`), millisecond precision; `0` lands at 1970 (L14). The OTLP `severityNumber` field is
  **never read** (L17): a record with `severityNumber: 17` and no text is stored as INFO.
- **Tag rules** (`ingest_tag_rules.go:98`) run per batch after a DB read of `sobs_tag_rules` on
  every batch (`loadTagRulesCtx`, `handlers_pages.go:771`), and evaluate `regex` conditions with
  `compileUserRegex` (regexp2, backtracking, `mask_regex.go:38`) **per row**. Neither pattern is
  reused here: config is cached (§3.4) and regexes are stdlib RE2, compiled once.
- **Record id.** `recordIDForLog(ts, service, traceID, spanID)` (`handlers_pages_logs_errors.go:181`)
  keys tags. Anything that remaps service, trace id or timestamp must run before tag rules.
- **Zero-DDL config store.** `sobs_app_settings` (`schema.sql:742`) is a `Key`/`Value`
  ReplacingMergeTree read by `appSetting` (`dbutil.go:258`) and written by `setAppSetting`
  (`handlers_forms.go:31`). It is in `writableTables` (`internal/store/chdb.go:198`). No fixture
  holds a `logs.config` key (`tar -xzOf go/testdata/fixtures/seeds.tar.gz | grep -c logs.config`
  → 0, same for `base.tar.gz`).
- **Metric landing tables.** `otel_metrics_sum` has `IsMonotonic` and `AggregationTemporality`
  (`schema.sql:150-166`); `otel_metrics_histogram` has `Count`, `Sum`, `BucketCounts`,
  `ExplicitBounds`, no Min/Max (`:168-187`). The MVs into `otel_metrics_1m_agg` store
  **`avgState(Value)`** and `sumState(1)` per minute for sums, and `avg(Sum/Count)` +
  `sum(Count)` for histograms (`:203-243`). That rollup has no TTL; raw tables keep 48 h.
  OTLP metric rows are built in `ingestOTLPMetrics` (`otlp_ingest.go:460-530`); copy its row
  shape and Go types.
- **Background workers** start in `startBackgroundWorkers` (`background_tasks.go:26-33`), which
  returns early under `cfg.Parity` or with no DB. There is no graceful shutdown in production
  (`main.go`: `http.ListenAndServe`, killed by the orchestrator).
- **Settings nav.** `base.html:976` highlights Settings for `request.endpoint in
  ('view_settings', …)`. `go/testdata/manifest.json` has no `/settings/logs*` path. Settings
  routes are exact paths (`server.go:174-178,277`).

## 3. Shared design

### 3.1 Stage order (fixed)

Inside `ingestOTLPLogs`, after the row maps are built and before `enqueueWrite`:

```
build rows (+ per-row meta, PR 3)              -- PR 1 fixes timestamps and severity here
cfg := s.logsConfig()                          -- cached, §3.4; empty config = no-op fast path
for each row: pipelines (§6)                   -- fail open per row, §3.3
kept := exclusion (§7)
enqueueWrite: insert kept; rememberLogAttrKeys(kept), rememberAttrKeys(kept…); applyTagRules(kept)
  on error: return as today (no metrics, no SSE)
observe log metrics on ALL rows (§8)           -- excluded logs still count (requirement B7)
SSE broadcast: ALL rows (post-pipeline)        -- requirement B5/B7: live tail sees excluded logs
return len(rows)                               -- accepted count is unchanged by exclusion
```

- When `kept` is empty, skip `enqueueWrite` entirely (no empty insert) and go straight to the
  metrics step.
- Metrics are observed **after** the write succeeds. A failed write returns an error, the OTLP
  client resends the batch, and observing before the write would count it twice.
- The returned count stays `len(rows)`: excluded logs were accepted on purpose, so OTLP partial
  success doesn't apply.
- `/tail` shows excluded logs (requirement B5). The page help says so, so nobody
  hunts for a tailed line in `/logs`.

### 3.2 Scope

Only the `/v1/logs` OTLP writer (JSON and protobuf, all encodings, since both reach
`ingestOTLPLogs`). The four writers in §2 are out of scope by design; the settings page says
"applies to logs received on /v1/logs".

### 3.3 Fail open

Ingest must never lose a log because of this feature.

- A stored document that isn't valid JSON compiles to the **empty** config. Log once with
  `log.Printf`, and show a red banner on `/settings/logs`.
- Load-time validation is **per item**, unlike the strict whole-document check at save. Load
  can fail where save passed, because the rules depend on state that changes (a group-by key
  marked sensitive later, §8.2). An item that fails is disabled; the rest stay live, and the
  banner lists the disabled items. One bad log metric must never switch exclusion off.
- Pipelines run on a **clone** of the row (shallow map copy plus a copy of `LogAttributes`),
  made only when at least one enabled pipeline's filter matches. A `recover()` around the row's
  pipeline run discards the clone and keeps the original row. Count recoveries in a counter shown
  on the page.
- A DB error while loading the config is not cached: this batch runs with no stage, and the next
  batch retries. Load with a direct `s.db.Execute("SELECT Value FROM sobs_app_settings FINAL
  WHERE Key = ? LIMIT 1", "logs.config")` and check `err`. **Don't** use `appSetting` /
  `appSettingRaw`: they return `""` on error (`dbutil.go:268-273`), so a transient failure
  would be cached as the empty config and silently switch exclusion off until restart.

### 3.4 Config storage and cache

One `sobs_app_settings` key, **`logs.config`**, holds one JSON document. One key means one
atomic save and one cache entry:

```json
{
  "version": 1,
  "pipelines": [
    {"name": "nginx access", "enabled": true, "filter": "service:nginx",
     "processors": [
       {"type": "regex", "source": "body",
        "pattern": "^(?P<client_ip>\\S+) \\S+ \\S+ \\[[^\\]]+\\] \"(?P<http_method>[A-Z]+) (?P<http_path>\\S+)[^\"]*\" (?P<http_status>\\d{3})"},
       {"type": "remap", "from": ["@http_status"], "to": "@http.status_code", "keep_source": false}
     ]},
    {"name": "json apps", "enabled": true, "filter": "",
     "processors": [{"type": "json"}, {"type": "remove", "keys": ["password", "auth.*"]}]}
  ],
  "exclusion_filters": [
    {"name": "drop debug", "enabled": true, "query": "status:debug", "percent": 100},
    {"name": "health checks", "enabled": true, "query": "@http.route:/healthz", "percent": 90}
  ],
  "log_metrics": [
    {"name": "logs.checkout.errors", "enabled": true, "query": "service:checkout status:error",
     "group_by": ["@http.route"]},
    {"name": "logs.payments.amount", "enabled": true, "query": "service:payments",
     "measure": "@amount", "unit": "USD", "bounds": [1, 5, 10, 50, 100, 500, 1000]}
  ]
}
```

- **Cache.** A `logsCfg atomic.Pointer[logsConfigCompiled]` field on `server`. `nil` means "not
  loaded"; the first ingest loads and compiles it. The save handler stores the new value, then
  swaps in the newly compiled config, so changes apply on the next batch with **no per-batch DB
  read**. (A per-batch `appSetting` read would also add an `Execute` to every FakeDB ingest test.)
  SOBS is single-process (embedded chDB), so invalidate-on-save is enough. PR 5 also resets the
  pointer to `nil` in `handleMaskingKeysCreate` / `handleMaskingKeysDelete`
  (`handlers_forms.go:722,742`), so the sensitive-key check (§8.2) re-runs when masking keys
  change. Setting a pointer changes no response bytes.
- **Sections land with their PRs.** PR 3 makes only `pipelines` live and rejects a non-empty
  `exclusion_filters` or `log_metrics` at save ("not supported yet"). PR 4 and PR 5 lift that
  and add their page sections.
- **Compiled form.** Filters and queries parsed once (`parseKVForIngest`, §5), regexes compiled
  once, metric definitions resolved to accessors. Counters (§6.5, §7.3, §8.7) live on the
  compiled config and reset on save and on restart; the page shows "since <time>".
- **Limits** (validation errors at save): document ≤ 256 KiB; ≤ 20 pipelines, ≤ 20 processors
  each; ≤ 20 exclusion filters; ≤ 50 log metrics; names non-empty, ≤ 80 chars, unique per
  section; regex ≤ 2 KiB; `remove.keys` ≤ 50; `group_by` ≤ 4; `bounds` ≤ 30 strictly ascending
  finite numbers.
- **Errors** carry a JSON path: `pipelines[0].processors[2].pattern: no named group`.

## 4. PR 1 — L14 and L17 fallbacks

### 4.1 L17: `severityNumber`

```go
// otlpSeverityNumber reads LogRecord.severityNumber leniently, like spec 02's otlpSpanKind:
// a JSON number, a numeric string (protojson renders enums as numbers here, otlp_proto.go:45),
// or an enum name such as "SEVERITY_NUMBER_WARN2". Out of range (not 1..24) → 0.
func otlpSeverityNumber(v any) int

// severityTextFromNumber maps OTLP ranges: 1-4 TRACE, 5-8 DEBUG, 9-12 INFO, 13-16 WARN,
// 17-20 ERROR, 21-24 FATAL; 0 → "".
func severityTextFromNumber(n int) string
```

`level := upper(trim(severityText))`; if empty, `severityTextFromNumber(otlpSeverityNumber(…))`;
if still empty, `INFO` (today's default). `SeverityNumber` stays `severityNumber(level)`, so the
stored numbers remain the canonical 1/5/9/13/17/21 that spec 06's status buckets assume. The text
wins when both are present (today's behaviour; captured cases send text only).

### 4.2 L14: timestamp

`ts := timeUnixNano`; if 0, `observedTimeUnixNano`; if still 0, `time.Now().UnixNano()`. This is
the OTel data-model rule. protojson renders `observed_time_unix_nano` as the string key
`observedTimeUnixNano`, which `otlpInt` (`otlp_ingest.go:174`) already parses.

### 4.3 Golden neutrality (verified offline)

The manifest has 5 captured OTLP log records: `post__v1_logs__ingest` and `__tagmatch` (2
records) as JSON, `__ingest_gzip` (decoded with `base64 -d | gunzip -c`), and `__ingest_proto`
(hex dump: `LogRecord` fields 1 `time_unix_nano`, 3 `severity_text`, 5 body, 6 attributes; no
field 2 `severity_number`, no field 11 `observed_time_unix_nano`). All five carry a non-zero
`timeUnixNano` and a `severityText`. `grep -c 'observedTimeUnixNano\|severityNumber'
go/testdata/manifest.json` → 0. Seeds insert rows directly, not over OTLP. Replay must still pass
unchanged.

### 4.4 Tests

Plain `go test`, FakeDB capturing inserted rows: `severityNumber: 17` without text → `ERROR`/17;
`"SEVERITY_NUMBER_WARN2"` → `WARN`/13; `"9"` → `INFO`; text `debug` plus number 17 → `DEBUG`
(text wins); 0 or 99 with no text → `INFO`. Timestamp 0 + observed → observed; both 0 → within 5 s
of now; non-zero → unchanged.

## 5. PR 2 — `parseKV` and `matchKV`

### 5.1 One grammar, two back ends

Spec 05 PR 1 exposes only `compileKV` (query → SQL). The ingest stage needs the same language
evaluated in Go: filters on pipelines, exclusion filters and log metrics should be what users
type in `/logs/explore` (spec 06), so the explorer can preview them. **Amend spec 05 PR 1**: split
the compiler into `parseKV(q string) (*kvExpr, error)` plus a SQL emitter, with
`compileKV = emit(parseKV(q))`. If PR 1 has already merged, this PR does the refactor; the
existing `compileKV` tests must pass unchanged. The grammar exists once.

**As built:** spec 05 PR 1 already did the split (`parseKV` is in `kvquery_parse.go`), so this PR
has no refactor to do.

```go
// kvField gains a Go accessor over the stored-form ingest row (§2). Nil means "not available at
// ingest"; parseKVForIngest rejects queries that use such a field.
Get func(row map[string]any) string

// parseKVForIngest = parseKV + reject (a) reserved fields with nil Get, (b) `pattern:` (spec 06
// PR 4 is SQL-only), with "pattern: is not supported in ingest filters" style errors.
func parseKVForIngest(q string, p kvProfile) (*kvExpr, error)

// matchKV evaluates e against one row. Pure, no allocation per leaf beyond lower-casing.
func matchKV(e *kvExpr, p kvProfile, row map[string]any) bool
```

`logKVProfile` (spec 06 §2.2) gets a `Get` for `service`, `status`, `trace_id`, `span_id`, `env`,
`version`, `host`, `event`. Attribute lookups read `row["LogAttributes"].(map[string]any)`.

### 5.2 Semantics: Go must equal SQL

SQL is the reference, because the explorer shows SQL results. Go must match it exactly:

| SQL (spec 05/06) | Go |
|---|---|
| `positionCaseInsensitiveUTF8(Body, ?) > 0` | `strings.Contains(lower(Body), lower(term))` with `strings.ToLower`; differential seeds decide non-ASCII |
| `col = ?`, `IN (…)` | `==`, any `==` |
| `col LIKE ?` (only `*` → `%`; `%`, `_`, `\` escaped as literals) | glob where `*` matches any run of characters **including newlines**; everything else literal |
| `mapContains(LogAttributes, ?)` | key present in the map (value may be `''`) |
| `LogAttributes[?]` on a missing key → `''` | missing → `""` |
| `ifNull(toFloat64OrNull(x) <op> ?, 0)` | `parseCHFloat(x)` ok and comparison true. Mirror `toFloat64OrNull`; the seeds below decide `1e3`, ` 5`, `5 `, `+5`, `inf`, `nan`, `0x10`, `1_000`, `''` |
| `NOT (…)` | `!(…)`; every leaf is total (no NULL), so plain negation is exact |
| status: `toString(intDiv(SeverityNumber + 3, 4)) = ?` | `strconv.Itoa((n+3)/4) == v`, with `n` read from `int`, `int64`, `uint8` or `float64` |
| `lower(TraceId) = ?` | `strings.ToLower(TraceId) == v` |
| `env`: `if(mapContains(LA, name), LA[name], LA[deployment.environment])` | same branch in Go |
| HTTP semconv alias pairs (spec 05 §2.3) | same `if(mapContains…)` shape |

### 5.3 Differential test (`//go:build chdb`)

Insert about 40 log rows into a temp store (`store.Open` + `splitSQLStatements(schemaSQL)`, the
spec 03 recipe). Run about 60 queries through both back ends and assert identical id sets: SQL
`SELECT id … WHERE <compileKV>` against Go `matchKV` over the **insertion maps** (the form ingest
holds, not rows read back). The corpus must seed the likely divergences:

- non-ASCII case folding (`É`/`é`, `ß`, Turkish `İ`)
- `LIKE` patterns with literal `%`, `_`, `\` and a body with a newline
- the numeric strings in §5.2
- missing key vs a present `''` value, under `@k:*`, `-@k:*` and `@k:""`
- `NOT` over a missing numeric (`-@code:>=500` must keep keyless rows)

On any mismatch, change Go to match SQL. Add a `Dockerfile.ci` line (`-tags chdb -run
TestMatchKVDifferential ./cmd/sobs/`), or the test never runs in CI.

A plain unit test pins the same vectors with literal expected booleans, so CI without chdb still
covers `matchKV`.

## 6. PR 3 — Ingest stage, pipelines and `/settings/logs`

### 6.1 Per-row meta

`ingestOTLPLogs` builds a parallel `[]logMeta{sevExplicit, tsExplicit bool}` (from PR 1's
inputs: text or number 1–24 present; `timeUnixNano` ≠ 0). It is never inserted.

### 6.2 Pipeline semantics

Pipelines run in order. A pipeline runs on a row when it is `enabled` and its `filter` is empty
or `matchKV` true **on the row as modified by earlier pipelines**. Processors run in order.
Rule for every processor: **nothing overwrites an existing attribute except an explicit `remap`
to an `@key`.** `LogAttributes` already holds the merged resource attributes that spec 06's
`env`/`host` read, so auto-extraction must not clobber them.

### 6.3 Processors

**`json`** `{ "type": "json", "reserved": true }`
- Applies when `TrimSpace(Body)` starts with `{`, `len(Body) ≤ 65536`, and the whole body decodes
  as one JSON object (`json.Decoder` with `UseNumber`, then `dec.More()` false).
- Flattens nested objects with `.` (`{"http":{"status":200}}` → `http.status=200`). Below depth
  4 the remaining object is stored as compact JSON text. Arrays are stored as compact JSON text,
  `null` is skipped, and numbers keep their literal text (`1.50` stays `1.50`). Values pass
  through `otlpStringifyAttrs`, so booleans render `True`/`False` like OTLP attributes.
- At most 256 new keys per record, taken in sorted key order. If more exist, set
  `sobs.pipeline.truncated=True`.
- `reserved` (default true) looks up these keys **among the JSON-derived keys only**; the first
  present key wins:

| Target | Keys | Applies when | Source key |
|---|---|---|---|
| message → `Body` | `message`, `msg` | always | removed (else the body is stored twice) |
| status | `status`, `level`, `severity`, `loglevel`, `lvl` | `!sevExplicit` | kept |
| service → `ServiceName` | `service` | `ServiceName == ""` | kept |
| trace id / span id | `trace_id`, `traceId`, `trace.id` / `span_id`, `spanId`, `span.id` | column empty | kept |
| timestamp | `timestamp`, `@timestamp`, `time`, `ts`, `date` | `!tsExplicit` | kept |

The auto-remap never overrides what OTLP sent. An explicit `remap` always does. Values convert as
in `remap` below; an unconvertible value leaves the field unchanged.

**`regex`** `{ "type": "regex", "source": "body" | "@key", "pattern": "…" }`
- stdlib `regexp` (RE2, linear time), compiled at config load. It needs at least one named
  group. Go group names are `[A-Za-z0-9_]`, so use `remap` to rename to dotted keys.
- `FindStringSubmatch` on the source (first 65536 bytes only), unanchored; anchor with `^…$` if
  wanted. Each non-empty named group becomes an attribute (existing keys win). No match → no-op.
- No grok macro library. regexp2 (`compileUserRegex`) is **not** allowed here: it backtracks,
  and this runs on every log.

**`remap`** `{ "type": "remap", "from": ["@a", "@b"], "to": "<target>", "keep_source": true }`
- The first `from` key present with a non-empty value is the source. `from` holds attribute keys
  only.
- `keep_source` defaults to `true` (non-destructive, a SOBS choice). With `false`, the source key
  is deleted after a successful remap.

| `to` | Conversion; failure leaves the field unchanged |
|---|---|
| `status` | `normalizeStatus` (table below); sets `SeverityText` **and** `SeverityNumber = severityNumber(text)` together |
| `service` | non-empty, ≤ 255 bytes |
| `message` | `Body = v` |
| `trace_id` | 32 hex → lower-cased; 16 hex → left-padded with 16 zeros; else unchanged |
| `span_id` | 16 hex → lower-cased |
| `timestamp` | `parseLogTime` (below); must fall in `[now − 30 d, now + 1 h]`, then `Timestamp = nsToISO(ns)` |
| `@key` | `LogAttributes[key] = v` (overwrites: the only overwriting operation) |

`normalizeStatus(v)`, trimmed and case-insensitive. Numbers are tried first:

| Input | Result |
|---|---|
| integer 0, 1, 2 / 3 / 4 / 5, 6 / 7 (syslog) | FATAL / ERROR / WARN / INFO / DEBUG |
| 10 / 20 / 30 / 40 / 50 / 60 (pino, bunyan) | TRACE / DEBUG / INFO / WARN / ERROR / FATAL |
| any other number | unchanged |
| starts with `emerg`, `panic`, `crit`, `alert`, `fatal`, or is `a`, `c`, `f` | FATAL |
| starts with `e` (after the line above) | ERROR |
| starts with `w` | WARN |
| starts with `i`, `n` (notice), or is `ok`, `success` | INFO |
| starts with `trace`, `verbose` | TRACE |
| starts with `d` | DEBUG |
| anything else | unchanged |

Test vectors: `"Warning"`→WARN, `"err"`→ERROR, `"emergency"`→FATAL, `"3"`→ERROR, `"30"`→INFO,
`"9"`→unchanged, `"notice"`→INFO, `"verbose"`→TRACE, `"dbg"`→DEBUG, `"xyz"`→unchanged.

`parseLogTime(v)`:
- All digits: < 1e11 → seconds; < 1e14 → ms; < 1e17 → µs; else ns.
- Decimal `1704164645.123`: float seconds.
- Otherwise the first matching layout: `time.RFC3339Nano`, `2006-01-02T15:04:05.999999999`
  (UTC), `2006-01-02 15:04:05.999999999` (UTC), `2006-01-02 15:04:05.999999999Z07:00`.

`parseLogTime` vectors (a pure function, no clock): `1704164645` → `2024-01-02T03:04:05Z`;
`1704164645000` → same; `"2024-01-02T03:04:05.678Z"` → that instant; `"2024-01-02 03:04:05"` →
UTC; `"yesterday"` → error.

`remap` range vectors use an injectable clock, `now = 2024-01-10T00:00:00Z`: `2024-01-02` is
applied; `1990-01-01` and `now + 2 h` leave `Timestamp` unchanged.

**`remove`** `{ "type": "remove", "keys": ["password", "auth.*"] }`
- Deletes attributes by exact key, or by prefix for `p.*` (matches keys starting with `p.`),
  from **all three** maps: `LogAttributes`, `ResourceAttributes` and `ScopeAttributes`. OTLP
  ingest copies resource and scope keys into `LogAttributes` **and** keeps them in their own
  columns (§2), so removing from one map alone would leave the value stored.
- It does not touch `Body` or other columns, so it is not a redaction tool for values inside the
  message. Output masking (`/settings/masking`) covers display.
- This removes **attributes**. Dropping whole **logs** is only done by exclusion filters (§7),
  so there is a single drop mechanism.

### 6.4 Invariants after the pipeline (test them, plus fuzz seeds)

`ServiceName`, `Body` are strings; `SeverityText` ∈ {TRACE, DEBUG, INFO, WARN, ERROR, FATAL} or
the client's original upper-cased text; `SeverityNumber == severityNumber(SeverityText)`;
`Timestamp` has the `nsToISO` format; `TraceId` is `""` or 32 lower hex (or the client's original
value); `LogAttributes` is `map[string]any` with string values only. A fuzz target
(`FuzzLogPipeline`, seed corpus only under plain `go test`) runs random bodies through every
processor type and checks these.

### 6.5 `/settings/logs`

- New file `handlers_logs_settings.go`. Register `GET`/`POST /settings/logs` and `POST
  /settings/logs/preview` with `s.route`. These are new exact paths, unguarded, so return 405 for
  other methods. Endpoint name `view_logs_settings` goes in `urlmap_native.go`'s `init()` (create
  or reuse, spec 03). Render with endpoint **`view_settings`** so the Settings nav item is
  highlighted without editing `base.html` (§2). Don't add the page to `aiActionPageTemplates`.
- **GET** shows three sections (Pipelines, Exclusion filters, Log metrics). Each has a summary
  table (name, enabled, filter/query, counters), a `<textarea>` holding that section's JSON
  (pretty-printed), Save and Preview buttons, and copy-paste examples. A red banner appears when
  the stored document is invalid. The help text covers:
  - the stage order (§3.1)
  - scope: `/v1/logs` only
  - pipelines change logs before storage, are not retroactive, and remapping service, trace or
    timestamp changes the record identity used by tags
  - exclusion warnings (§7.4)
- **POST** (`section`, `json`) parses the section and merges it into the stored document. It
  validates the **whole** document with the §3.4 limits; on success it calls `setAppSetting`,
  swaps the cache and redirects with 303 and a flash. On failure it re-renders with 200, the
  errors and the submitted text, and saves nothing. A structured form editor is deferred (§11):
  SOBS is single-user, and a validated JSON editor with examples is the cheapest complete UI.
- Pipeline counters per pipeline: rows matched, rows changed, recoveries.

### 6.6 Preview (`POST /settings/logs/preview`, htmx partial)

Pipelines: take the newest 20 stored logs matching an optional `q` (`compileKV(q,
logKVProfile)`, whole-second `TimestampTime` bounds over the last hour), run the **draft**
pipelines on clones, and render before/after rows with the changed fields highlighted.

- Values pass through the template `mask` filter. Attribute maps must be built as
  `*jsonenc.Object` with sorted keys: `maskPayloadJSON` turns a Go map into the mask string
  (02 §0, output masking types).
- Limitation, stated on the page: stored logs have already been through the **current**
  pipelines (requirement B1 also covers live-log preview). A ring buffer of raw recent logs is deferred (§11).

## 7. PR 4 — Exclusion filters

### 7.1 Semantics

Filters are evaluated in order on the post-pipeline row; the **first** enabled filter whose
`query` matches decides (a SOBS choice).
The row is excluded when `sample(key, filter) < percent`, else kept. `query` must be non-empty.
`percent` is 0–100 with at most 2 decimals and defaults to 100.

### 7.2 Sampling key

`key = TraceId` when non-empty (trace-consistent: every log of a trace gets the same decision,
requirement B8), else `recordIDForLog(...)` of the post-pipeline row. `sample = fnv1a64(filter.name
+ "|" + key) % 10000 / 100.0`. Deterministic, so tests are exact and replays reproducible.

### 7.3 Counters

Per filter: matched and excluded since the config was loaded. Shown on the page.

### 7.4 Warnings on the page (and in cross-doc notes)

- Excluded logs are **not stored**: they can't be searched, they get no tags, and they can't be
  recovered.
- They still count in log metrics (§8) and still show in `/tail`.
- They lower `log_volume`, `error_volume` and `error_ratio` in `v_derived_signals_1m`
  (`schema.sql:354`), which shifts anomaly baselines, and spec 01's `log` monitor no longer
  sees them. To alert on excluded traffic, define a log metric (PR 5) and use spec 01's `metric`
  condition on it.

### 7.5 Preview

For each draft filter: `SELECT count(), countIf(<compileKV>) FROM (SELECT … FROM otel_logs WHERE
<TimestampTime/Timestamp last hour> ORDER BY Timestamp DESC LIMIT 10000)`. Render "matches N of
M recent stored logs (P %); at percent X, about P·X/100 % would be excluded", plus a link to
`/logs/explore?q=<query>` (spec 06 PR 2). The quote-free `?` rule applies (spec 05 §2.4).

## 8. PR 5 — Log-based metrics

### 8.1 Definition

`{name, enabled, query, group_by, measure, unit, bounds}`.

- `name` matches `^logs\.[a-z0-9_]+(\.[a-z0-9_]+)*$`, ≤ 100 chars. **The prefix is required.**
  Spec 02's rate SQL takes `any(AggregationTemporality)` per series, so a log metric sharing a
  name with a cumulative SDK counter would corrupt both.
- `query` may be empty (all logs).
- `measure`: empty → **count** metric; `@key` → **distribution** over that attribute.
- `bounds` (distribution only) default to the OTel SDK defaults `[0, 5, 10, 25, 50, 75, 100, 250,
  500, 750, 1000, 2500, 5000, 7500, 10000]`.
- `unit` ≤ 20 chars, stored in `MetricUnit`.

### 8.2 Group-by validation (at save)

- Allowed keys: `status`, `env`, `version`, `host`, `event`, `@k`. `service` is implicit
  (`ServiceName` column), so listing it is an error. `trace_id`/`span_id` are rejected (one
  series per log).
- Rejected: keys whose metric attribute name starts with `telemetry.`, `process.`, `os.` or
  `runtime.`, because `attrFingerprint` skips those prefixes (`otlp_ingest.go:195-198`) and series
  would collide; two keys mapping to the same attribute name (`env` and `@env`); `sobs.overflow`.
- Rejected: keys in `activeSensitiveKeys()` (`output_mask.go:28`, after `normalizeSensitiveKey`).
  Group-by copies attribute values into metric `Attributes`, and a sensitive value must not leak
  there.
- `group_by` ≤ 4, so with the fixed attribute set a fingerprint never sees more than 8 pairs.

Metric attribute names: reserved keys use their name (`status` values are the `EnumLabel`
spelling, e.g. `error`); `@k` → `k`. A missing value → `""`. Values over 200 bytes are truncated
(cardinality).

### 8.3 Accumulator: one row per series per minute

`mv_otel_metrics_1m_sum` stores `avgState(Value)`, so a minute with two delta rows for the same
series would show the average, not the total. **Exactly one row per (metric, service, attrs,
minute)** keeps the rollup exact. Achieve it this way:

- Bucket by **arrival minute** (server clock at observe time), not log timestamp. Late or
  1970-stamped logs then can't reopen a flushed minute. This deviates from requirement B6 (10 s
  buckets); 10 s is deferred (§11).
- In memory: `map[seriesKey]*logMetricAgg` under one mutex. `seriesKey` = metric index, service,
  minute, and sorted `k=v` pairs joined by `\x00`. Build it from the **final** attributes, after
  the 200-byte value truncation and the overflow substitution below. Two raw values that
  truncate to the same string would otherwise make two rows with one fingerprint in one minute,
  breaking the one-row invariant. A count metric holds `float64`; a distribution
  holds `count uint64, sum float64, buckets []uint64` (len(bounds)+1, OTel explicit-bound rule:
  bucket i covers `(bounds[i-1], bounds[i]]`).
- Distribution: `strconv.ParseFloat(trim(v))`; NaN/Inf/unparseable → skipped (counter).
- **Cap:** ≤ 1000 series per metric per minute, service included. Beyond the cap the series
  attributes become `{"sobs.overflow": "True"}` (service kept), and a counter records it.
  Attribute values are user-controlled, and the box has 1 GB.
- `ponytail: one global mutex; shard by metric if ingest profiling shows contention.`

### 8.4 Flush

`s.logMetricsFlushLoop()` is started from `startBackgroundWorkers`, so parity replay never runs
it. Every 10 s it removes the buckets whose minute is **closed** (`minute < floor(now, 60 s)`),
builds the rows and calls `s.enqueueWrite` to insert into `otel_metrics_sum` /
`otel_metrics_histogram` via `insertRowsNormalized`. A closed minute never receives new
observations (arrival bucketing), so each series-minute flushes exactly once. If the insert
fails, log it and drop the rows: no retry loop, so memory stays bounded. There is no graceful
shutdown, so a restart loses at most the open minute plus one flush interval (≈ 70 s) of
**metric** points; the logs themselves are stored. The page states this.

### 8.5 Row shape (copy `ingestOTLPMetrics`' Go types)

| Column | Count metric | Distribution |
|---|---|---|
| `TimeUnix` | `nsToISO(minuteStartNs)` | same |
| `ServiceName`, `MetricName`, `MetricUnit` | row service, `name`, `unit` | same |
| `MetricDescription` | `"SOBS log-based metric: " + query`, truncated to 200 chars | same |
| `Attributes` | group attrs (`map[string]any`, string values) | same |
| `AttrFingerprint` | `attrFingerprint(attrs)` | same |
| `Value` / `Count`, `Sum`, `BucketCounts`, `ExplicitBounds` | count in the minute | per-minute count, sum, buckets, `bounds` |
| `IsMonotonic`, `AggregationTemporality` | `1`, `1` (delta) | —, `1` |
| `Flags` | 0 | 0 |

### 8.6 Where the metric shows up (no extra code)

- `/metrics/anomaly?metric=logs.x`: the 1 m rollup holds `Value` = per-minute count, since there
  is one row per minute. Baseline and anomaly scoring work as they do for any metric. Verified:
  `v_otel_metrics_anomaly` (`schema.sql:257-352`) reads `v_otel_metrics_1m` with no kind or
  sample-count filter, and the handler filters only metric, service, fingerprint and time
  (`handlers_pages.go:2215-2245`).
- Spec 04 catalog (PR 1) and explorer: counts via PR 3's delta branch (`Σ/step`); distributions
  via the delta histogram path (spec 04 §5, temporality 1).
- Spec 01 `metric` condition: `counterRateSQL` delta branch. This is the recommended monitor for
  excluded traffic (§7.4).
- Retention: raw rows 48 h (`SOBS_RAW_METRICS_TTL_HOURS`), then `otel_metrics_1m_agg` forever.
  For sums that keeps exact per-minute counts (`Value × SampleCount`, with `SampleCount = 1`);
  for distributions it keeps count and average only, so percentiles are limited to 48 h.
- No backfill: a new metric starts empty. Minutes with no matching log have no row (a gap,
  not 0).

### 8.7 Page section

Per metric: series in the last flushed minute, overflow count, skipped (non-numeric) count, and
links to `/metrics/anomaly?metric=<name>` and (once spec 04 lands) `/metrics/explorer`. Preview:
the matching-log count over the last hour, plus an estimated series count `uniqExact(<group
exprs>)` via `kvGroupExpr` over the same window against the 1000 cap, with a link to
`/logs/explore?q=…&viz=timeseries` (spec 06 PR 3).

## 9. Golden corpus

- PR 1: neutral, verified in §4.3.
- PR 2: no route.
- PRs 3–5:
  - The fixtures hold no `logs.config`, so the stage compiles to the empty config and every row
    passes through unchanged. The fast path must not even clone.
  - The new routes are absent from the manifest.
  - The flush loop doesn't run under parity.
  - The config load adds one `sobs_app_settings` read per process, not per batch.
  - FakeDB ingest tests whose responders answer every query with a generic row may now feed a
    garbage `logs.config`; that compiles to the empty config (fail open), so assertions on
    inserted rows hold.
- PR 6 (a link from `/settings`, `settings.html`, captured `get__settings`) and any `/logs`
  link to the page join spec 03 §9's batched re-capture.

## 10. Test plan (85 % coverage floor)

- PR 1: §4.4.
- PR 2: vector unit test, `FuzzParseKV`-style seeds for `matchKV` panics, and the chdb
  differential test (§5.3) with its `Dockerfile.ci` line.
- PR 3:
  - Each processor's vectors (§6.3).
  - Pipeline filter sees earlier changes.
  - No-overwrite rule.
  - `json` limits (64 KiB, depth 4, 256 keys + truncated flag).
  - Fail open on an injected panic (keeps the original row).
  - Empty-config fast path makes no clones (assert via a counter).
  - Invariants fuzz (§6.4).
  - Save validation error paths with JSON paths.
  - 405s.
  - Cache swap on save.
  - Preview masking (a sensitive key renders masked).
- PR 4:
  - First-match rule, percent 0 / 100 / 50 (exact counts with the deterministic hash).
  - Trace consistency: two logs, same trace → same decision.
  - Excluded rows are not inserted, not tagged, but are broadcast and counted in metrics.
  - All-excluded batch makes no `enqueueWrite`.
  - A failed write observes no metrics and broadcasts nothing (no double count on retry).
  - The returned count is unchanged.
- PR 5:
  - Count and distribution aggregation, bucket edges (`v == bound` goes to bucket i).
  - Cap → overflow series.
  - Closed-minute-only flush, with an injectable clock.
  - Row shape exactly as §8.5.
  - Group-by validation errors (prefix, sensitive key, duplicate name, `service`, ids).
  - A chdb test inserts two flushes for different minutes and asserts `v_otel_metrics_1m` returns
    the per-minute counts.

## 11. Deferred

- Grok macro library and "kickstart a parser from a pattern" (spec 06 PR 4 has patterns); nested
  pipelines; the arithmetic, string-builder, lookup, URL, user-agent and GeoIP processors (GeoIP:
  `geoip.go` exists for web traffic, reuse it if asked).
- Live raw-log ring buffer for preview; a structured form editor.
- Pipelines and exclusion for `/v1/errors`, RUM and span-error rows (they feed the errors
  pages).
- Exclusion `sample_by` an arbitrary attribute; per-filter daily quotas (L13 is out of scope).
- 10 s metric buckets; min/max for distributions (needs DDL, gap X5); backfill of log metrics
  from stored logs.

## 12. Cross-doc effects

- Spec 05 §2.4: `parseKV` split (§5.1).
- Spec 06 §2.2: `logKVProfile` fields get `Get` accessors.
- Spec 01: the `log` condition doesn't see excluded logs; recommend a log metric plus a `metric`
  condition.
- 03 matrix: L8–L10 point here; L14 is folded into PR 1; new row L17.
