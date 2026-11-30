# Spec 06 — Log explorer: `key:value` search, volume chart, facets, analytics, patterns

Covers gap rows **L1** (search syntax), **L2** (attribute facets), **L3** (log volume chart),
**L4** (group-by analytics), **L5** (patterns with click-to-filter and trend) and, as a link
only, **L12** (surrounding-context view). Priority **P1** (L5, L12: P2). Effort M.

Requirements: `01_REQUIREMENTS.md` §B2 (search), §B3 (facets), §B4 (views, analytics,
patterns). SOBS today (`02_SOBS_CURRENT_STATE.md` §3): `/logs` filters by service, level, event
name, trace id, time, a regex on `Body` and a raw SQL `WHERE` (`handleViewLogs`,
`handlers_pages.go:2363-2649`). Counts exist only for level, service and the tags of the visible
rows. Top patterns are display-only (`computeAdvancedLogAnalysis`,
`handlers_pages_logs_errors.go:393`). No volume chart, no attribute facets, no group-by.

This spec reuses spec 05's `key:value` compiler (spec 05 §2) and its explorer layout. Read
spec 05 §2–§8 first; this spec only states what differs for logs.

## 0. Shape of the change

| PR | Content | Golden re-capture |
|---|---|---|
| **PR 1** | `logKVProfile` in `go/cmd/sobs/kvquery.go` plus one new `kvField` member (`EnumLabel`). No route | **None** |
| **PR 2** | New route `/logs/explore`: query box, volume chart stacked by status, log list (attribute columns, trace link, context link), facet panel, key autocomplete | **None.** Path under `/logs/`, rendered with endpoint `view_logs` (spec 03 §2 trick). Only new templates in `git diff --stat main -- templates/` |
| **PR 3** | `viz=timeseries` and `viz=toplist` on the same route, with log measures (count, error rate, unique count, numeric attribute aggregates) | **None** |
| **PR 4** | Patterns: `logFingerprintSQL`, the `pattern:` key, `viz=patterns` (sampled clusters with +/− filter links), `group=pattern` | **None** |
| **PR 5** (batched) | "Open in explorer" link on `/logs`, a `logs_help.html` paragraph, an `aiActionPageTemplates` entry | Yes. Join spec 03 §9's single re-capture PR |

All PRs are zero-DDL and read only `otel_logs` and `sobs_log_attr_keys`.

**Look and layout** (query bar, facet rail, strip height, row styling, side panel) are
[spec 11](11_ui_kit_and_explorer_layout.md). If its PR 1 has merged, call `ui_assets()` and use
its macros and `sobs-*` classes from the start.

**Ordering and dependencies.**
- PR 1 needs **spec 05 PR 1** (`kvquery.go`) merged. PR 1 is also what spec 01's `log`
  condition type needs for its `query` field (spec 01 §B), so land it early even if PRs 2–4 wait.
- PR 2 needs PR 1. PR 3 needs PR 2. PR 4 needs PR 2 (and PR 3 only for `group=pattern`).
- PR 3 shares the timeseries/top-list builders with spec 05 PR 3 through `exploreSource` (§5.1),
  **create-or-reuse**: whichever of the two PRs lands second refactors onto the struct the first
  one created, keeping the first one's tests green.
- No dependency on spec 02. Log ingest already stores everything used here.

## 1. Requirements `[must]` coverage (§B2–§B4)

| Requirement `[must]` | This spec | Notes |
|---|---|---|
| Implicit AND, `OR`, `-`, quoted phrases, parentheses (§B2) | ✅ §2 (spec 05 grammar) | |
| Free text over message | ✅ §2 | Case-insensitive substring of `Body` |
| `*:term` over all attributes | ❌ deferred (§11) | Needs `arrayExists` over `mapValues(LogAttributes)` |
| `@attr:value`; reserved attributes without `@` | ✅ §2 | `@` **always** means attribute (§2.1) |
| Wildcards `*`, numeric `>`/`<`, ranges `[a TO b]`, `@attr:*` exists | ✅ spec 05 §2.2 | `?` wildcard and `**` not supported |
| Facet panel: values + counts, click to filter (§B3) | ✅ §3.4 | Top 5 values, 7 fixed facets + up to 5 user keys |
| Measures with min/max slider, facet groups, aliasing | ❌ | Numeric aggregates live in analytics (§5) instead |
| List view, sortable by time (§B4) | ✅ §3.3 | Time only, newest or oldest first |
| Timeseries of count / unique / measure split by a facet | ✅ §5 | One group-by key (requirement B4 allows 3) |
| Top list, table | ✅ §5 | One view; pie and tree map ❌ |
| count, count unique, min, max, avg, sum, percentiles | ✅ §5.2 | |
| Multiple queries + formulas, timeshift, rollup functions | ❌ deferred | `error_rate` measure covers the common `a/b` case |
| Patterns: cluster, counts, scope-to-pattern filter | ✅ §6 | Sampled newest 10 000 logs, per requirement B4 |
| Pattern trend | ✅ §6.4 | Volume chart after filtering, or `group=pattern` |
| Pattern inspector, "grok rule from pattern" | ❌ | Grok belongs to spec 09 (pipelines) |
| Saved views | 🟡 URL holds the full state | Saved-report integration deferred (`/api/reports*` is captured) |
| Live tail | ✅ exists (`/tail`, `/logs` live mode) | Not touched |
| Log volume chart above the list (gap L3) | ✅ §3.2 | Stacked by status |
| Surrounding context (gap L12) | ✅ §3.3 link | Same service, ±1 min, oldest first |

## 2. Log profile (PR 1)

### 2.1 Compiler-wide rule for `@`

`@k` **always** compiles to an attribute lookup, even when `k` is a reserved key. Bare `k` is the
reserved field when `k` is reserved, otherwise an attribute. Log attributes named `level`,
`status`, `service` or `message` are common, and `@level:warn` must reach them. Spec 05 §2.2 is
amended with the same sentence (it was implicit there). Test it in both profiles.

### 2.2 Reserved keys

`<A k>` = `LogAttributes[?]` with arg `k`, plus the three HTTP semconv alias pairs from spec 05
§2.3 (compiler-wide). OTLP log ingest stores `LogAttributes = merge(resource, scope, record
attrs)` (`otlp_ingest.go:261`), so `@k8s.pod.name:x` works for OTLP logs. Free text:
`FreeText = ["Body"]`, i.e. `positionCaseInsensitiveUTF8(Body, ?) > 0`.

Spec 09 PR 2 gives every field below except `pattern` a Go accessor (`kvField.Get`) over the
ingest row, so pipelines, exclusion filters and log metrics evaluate the same queries at ingest.
A chdb differential test keeps the Go and SQL results identical.

| Key (aliases) | `kvField` | Notes |
|---|---|---|
| `service` | `ServiceName`, string | First sort-key column of `otel_logs` (`schema.sql:21`), so the cheapest filter |
| `status` (`level`) | `toString(intDiv(SeverityNumber + 3, 4))`, enum | See below. `level` is an alias because `/logs` calls the filter "level" |
| `trace_id`, `span_id` | `lower(TraceId)`, `lower(SpanId)`, id (arg lower-cased) | Mirrors `handleViewLogs` (`handlers_pages.go:2464-2470`). `/v1/errors` stores the client's spelling (`handlers_v1_ingest.go:273`), so the column must be lower-cased too |
| `env` | spec 05's `<fieldEnv>` shape (both semconv names) but over **`LogAttributes`** | Not `ResourceAttributes`: see below. `svcTagEnvExpr("LogAttributes")`, spec 10 §3.1 |
| `version` | `LogAttributes[?]`, arg `service.version` | `svcTagVersionExpr("LogAttributes")` |
| `host` | `LogAttributes[?]`, arg `host.name` | Reserved attribute (requirement B1). Kubernetes users want `@k8s.pod.name`; the cheat sheet says so |
| `event` (`event_name`) | `EventName`, string | Same column as `/logs`' event filter |
| `pattern` | PR 4, §6.2 | Not in the profile until PR 4 |

`duration`, `kind`, `resource` don't exist for logs. Bare, they are attribute keys like any
unknown key.

**Why `LogAttributes` for env/version/host (unlike spec 05).** The synthetic error rows that
OTLP *trace* ingest writes for ERROR spans have `ResourceAttributes = {}` but
`LogAttributes = merge(resource, scope, span attrs)` (`otlp_ingest.go:340,392,402`). OTLP log rows
carry resource attributes in both maps (`:259-261`). `/v1/errors`, RUM events and RUM errors
write `ResourceAttributes = {}` and no resource keys at all (`handlers_v1_ingest.go:276,415,462`),
so no env/version/host key matches them either way. Reading `LogAttributes` covers the most rows.
Trade-off: a record attribute with the same name overrides the resource one in the merge
(`mergeAttrs` order).

**Status buckets.** `SeverityText` is free-form (`otlp_ingest.go:246` upper-cases whatever the
client sent and defaults to `INFO`), so an enum over it can't be closed. `SeverityNumber` is set by
every `otel_logs` writer from the same table (`severityNumber`, `ai_emit.go:13`: TRACE 1, DEBUG 5,
INFO and unknown 9, WARN/WARNING 13, ERROR 17, CRITICAL/FATAL 21; `/v1/errors` and RUM write
17 or 9 directly, `handlers_v1_ingest.go:274,395-397,461`). `intDiv(SeverityNumber + 3, 4)` maps the
OTLP severity ranges 1–4, 5–8, … 21–24 to buckets 1–6 and an unset 0 to 0. The expression is
fixed Go text with numeric literals only, so contract §2.4 rule 1 (no quotes) holds.

| Input (case-insensitive) | Stored bucket | `EnumLabel` (bucket → spelling) |
|---|---|---|
| `trace` | `1` | `1 → trace` |
| `debug` | `2` | `2 → debug` |
| `info`, `notice` | `3` | `3 → info` |
| `warn`, `warning` | `4` | `4 → warn` |
| `error` | `5` | `5 → error` |
| `fatal`, `critical`, `alert`, `emergency` | `6` | `6 → fatal` |
| `unset` | `0` | `0 → unset` |

`unset` exists so every label compiles back (§2.3) and the unset chart series and its drill link
work; facets still hide bucket `0` (§3.4). Any other input is a compile error listing the allowed
values. `NOTICE` in `SeverityText` lands
in `info`, because `severityNumber` maps unknown text to 9. The cheat sheet says so. Exact
`SeverityText` matching is not offered (deferred, §11).

### 2.3 `kvField.EnumLabel`

Spec 05's `kvField.Enum` maps input → stored value, and facet links use its reverse. With
synonyms (`warn`, `warning` → `4`) the reverse isn't unique. Add one member:

```go
EnumLabel map[string]string // stored value -> canonical input spelling; nil = reverse of Enum (must be 1:1)
```

Facets, group labels and every `kvTerm` caller use `EnumLabel` when set. A unit test asserts that
for every profile either `EnumLabel` is set or `Enum` is one-to-one, and that every `EnumLabel`
value compiles back to its key (`compileKV("status:"+label)` → arg = the stored value).

### 2.4 Group-by

`kvGroupExpr` with `logKVProfile` accepts `service`, `status`, `env`, `version`, `host`, `event`
and any `@k`; `trace_id`/`span_id` are rejected (one group per log). `pattern` is added in PR 4.

### 2.5 Use in spec 01 log monitors

Spec 01's `log` condition compiles its `query` with `logKVProfile` at save time and stores the
text, not the SQL. `pattern:` is allowed there once PR 4 lands, which makes
`logFingerprintSQL` (§6.1) a **stable contract**: changing it silently changes what saved
monitors match. Its doc comment says so, and §8 pins its output with exact-string tests.

## 3. `/logs/explore` (PR 2)

### 3.1 Route, nav, window

- `s.route("/logs/explore", s.handleViewLogExplore)` next to `/logs` (`server.go:284`).
  `grep -c '"/logs/explore' go/testdata/manifest.json` must print `0` (checked when this spec
  was written: the manifest has only `/logs` (17 cases) and `/logs/help` under `/logs`).
- Render with `s.renderPageReq(w, r, "logs_explore.html", "view_logs", ctx)`. `base.html:912`
  highlights Logs for endpoint `view_logs`; `syncActiveNavLinks` prefix-matches `/logs/` after
  boosted navigation (spec 03 §2). Comment why in code.
- `url_for` name `view_log_explore` in `urlmap_native.go`'s `init()`.
- Method guard: anything but GET/HEAD → 405 with `Allow: GET, HEAD`.
- Not in `aiActionPageTemplates` until PR 5.
- Window: `pageWindow`/`seriesBounds` (spec 03 §3.5, spec 04 §2.2): `range`
  `15m|1h|4h|24h|7d`, default **1h**, `from_ts`/`to_ts` win, 7-day cap, ≤ 180 buckets. `<W>` is
  defined in §4.0 (it adds partition-pruning bounds).

### 3.2 Volume chart (gap L3)

Always shown above the list, for every `viz`. Stacked ECharts bar chart, one series per status
bucket present in the result (labels from `EnumLabel`, fixed colours: fatal/error red shades,
warn amber, info blue, debug/trace grey, unset light grey), zero-filled. It runs over the
**exact** window `<W>`; only the bucket axis comes from `seriesBounds`. So the first and last bars
may be partial, and the sum of all bars is the **exact** match count, shown as "N logs" in the
header. That replaces a `COUNT(*)`. (Spec 04's lesson was to floor only the timeseries window;
here the axis is floored but the data isn't, which is what makes the total exact.)

Drag-select on the chart sets `from_ts`/`to_ts` (ECharts `toolbox.feature.dataZoom`, as in spec 05
§5.3). Clicking a bar's status segment navigates to `viz=list` for that bucket with
`kvAppend(q, kvTerm("status", label, false))`, precomputed server-side as `drill_q` per series.

### 3.3 URL params and the list

| Param | Values | Default |
|---|---|---|
| `q` | query text (§2) | empty |
| `viz` | `list`, `timeseries`, `toplist` (PR 3), `patterns` (PR 4) | `list` |
| `sort` | `desc`, `asc` (by time) | `desc` |
| `cols` | comma list of ≤ 5 attribute keys | empty |
| `facets` | comma list of ≤ 5 extra attribute keys | empty |
| `limit`, `offset` | `parseLimit(r, 50)` capped at **500**, `parseOffset` | 50, 0 |
| `group`, `measure`, `of`, `top` | PR 3 (§5) | |

Unknown enum values fall back to defaults; keys in `cols`/`facets`/`of` pass the `KEYCHARS` check
and are args. List rows: time, status label (raw `SeverityText` as the tooltip when it differs
from the label), service, message (first 300 characters, cut in Go on a rune boundary; the full
`Body` in a `<details>`), the `cols` values, and an "attributes" `<details>` listing
`LogAttributes` sorted by key. Links per row:
- **trace** (when `TraceId` is set): `url_for('view_traces', trace_id=…)`;
- **context** (gap L12): `/logs/explore?q=<kvTerm("service", svc)>&from_ts=<ts − 60 s>&to_ts=<ts
  + 60 s>&sort=asc`. ponytail: a link, not an inline expansion; the row's own time is in the
  link text so the user can find it.

`limit + 1` rows, "Next" when the extra row exists, no `COUNT(*)` (the volume sum is the total).

### 3.4 Facet panel (gap L2)

Same mechanics as spec 05 §3.3 (+/− links via `kvAppend(q, kvTerm(…))`, own filter included,
count-only when `kvAppend` returns `ok=false` or the current `q` didn't compile). Fixed facets, in
order: `service`, `status`, `env`, `version`, `host`, `event`, `@exception.type`. Then the keys
from `facets=`. Top 5 non-empty values each. `@exception.type` is there because error paths write it
(`/v1/errors`, `handlers_v1_ingest.go:267`; the OTLP span-error rows, `otlp_ingest.go:393`). `status` shows bucket labels and skips bucket `0`.

### 3.5 Key autocomplete

As spec 05 §3.4, with the log record types. `LogAttributes` merges resource and scope attributes,
so all three are real `@` keys for logs:

```sql
SELECT DISTINCT AttrKey FROM sobs_log_attr_keys FINAL
 WHERE RecordType IN ('log', 'resource', 'scope') AND IsDeleted = 0
 ORDER BY AttrKey LIMIT 2000
```

(`rememberLogAttrKeys` / `rememberAttrKeys(…, "resource"|"scope")`, `otlp_ingest.go:274-276`.
Trace ingest also records `resource` keys, so a few suggestions may exist only on spans; they
just match nothing.)

## 4. SQL (PR 2)

Notation as spec 05 §4: `<Q>` = `compileKV(q, logKVProfile)` (omitted when empty). **No alias
equals an `otel_logs` column name**: `Timestamp`, `TimestampTime`, `TraceId`, `SpanId`,
`TraceFlags`, `SeverityText`, `SeverityNumber`, `ServiceName`, `Body`, `ResourceSchemaUrl`,
`ResourceAttributes`, `ScopeSchemaUrl`, `ScopeName`, `ScopeVersion`, `ScopeAttributes`,
`LogAttributes`, `EventName`. Args in text order; one builder func per query returning
`(sql, args)`. Sketches are **unexecuted**; the chdb test decides. Append the spec 05 §8
`SETTINGS max_execution_time = …, max_memory_usage = …` constants to every query below except
the key catalog.

### 4.0 Window `<W>` with partition pruning

`otel_logs` is `PARTITION BY toDate(TimestampTime)` and `ORDER BY (ServiceName, TimestampTime,
Timestamp)` (`schema.sql:20-21`), where `TimestampTime` is a separate `DEFAULT
toDateTime(Timestamp)` column. ClickHouse can't derive a `TimestampTime` range from a
`Timestamp` condition, so `timeWindowConditions("Timestamp", …)` alone (what `/logs` uses)
prunes no partition. `<W>` therefore has four conditions:

```sql
Timestamp >= parseDateTime64BestEffort(?, 9) AND Timestamp < parseDateTime64BestEffort(?, 9)
AND TimestampTime >= toDateTime(parseDateTime64BestEffort(?, 9))
AND TimestampTime <= toDateTime(parseDateTime64BestEffort(?, 9))
```

The first two are `timeWindowConditions`' exact bounds (`query_filters.go:182-190`, upper bound
exclusive). The last two are whole-second bounds: `toDateTime` floors, and the upper one must be
`<=` on the floored `to`, or a fractional `to` drops the last partial second. They only prune;
the exact pair decides. No `otel_logs` writer sets `TimestampTime` (checked: no
`"TimestampTime"` key in any non-test Go file), so the column default applies. The chdb test
asserts `countIf(TimestampTime != toDateTime(Timestamp)) = 0` after inserting through
`insertRowsNormalized`, and a row 0.4 s into the last second of the window is included. That
proves it for new inserts only; PR 2's manual checklist runs the same `countIf` once on a real,
older store (expected `0`; if not, the pruning bounds would hide rows and must be dropped).
Whether pruning actually happens is checked manually with `EXPLAIN indexes = 1` (the plan
should show the partition min-max condition); it's not a CI assertion.

### 4.1 Volume

```sql
SELECT toUnixTimestamp(toStartOfInterval(Timestamp, INTERVAL ? SECOND)) AS bucket_s,
       toString(intDiv(SeverityNumber + 3, 4)) AS lvl, count() AS n
  FROM otel_logs
 WHERE <W> [AND <Q>]
 GROUP BY bucket_s, lvl
 ORDER BY bucket_s, lvl
```

At most 180 × 7 rows.

### 4.2 List

```sql
SELECT Timestamp AS ts, toString(intDiv(SeverityNumber + 3, 4)) AS lvl, SeverityText AS sev,
       ServiceName AS svc, Body AS msg, lower(TraceId) AS tid, lower(SpanId) AS sid,
       LogAttributes AS attrs [, <A k1> AS c1, … , <A k5> AS c5]
  FROM otel_logs
 WHERE <W> [AND <Q>]
 ORDER BY ts DESC, svc, tid, sid, msg     -- ASC for sort=asc; the tiebreak keeps OFFSET paging stable
 LIMIT ? OFFSET ?                         -- limit + 1
```

Logs have no unique id and often share a timestamp (batch exporters), so the tiebreak runs through
every cheap column, then `msg`. Rows identical in all of them are indistinguishable anyway.

### 4.3 Facets (one scan)

Spec 05 §4.3's query with these tuples:

```sql
(toUInt8(1), toString(ServiceName)),
(toUInt8(2), toString(intDiv(SeverityNumber + 3, 4))),
(toUInt8(3), <fieldEnv over LogAttributes>),
(toUInt8(4), LogAttributes[?]),           -- service.version
(toUInt8(5), LogAttributes[?]),           -- host.name
(toUInt8(6), EventName),
(toUInt8(7), <A exception.type>)
[, (toUInt8(8), <A k>) …]                 -- facets=
```

The outer `WHERE fv != ''` drops missing keys; for facet 2 it also needs `AND NOT (fi = 2 AND
fv = '0')`, written quote-free as `NOT (fi = 2 AND fv = ?)` with arg `'0'`.

### 4.4 Key catalog

§3.5's query.

Queries per page load (`viz=list`): volume, list, facets, key catalog = 4.

## 5. Analytics (PR 3, gap L4)

### 5.1 `exploreSource`

Spec 05 PR 3's builders (step A top groups, step B floored timeseries, top list) are written
against `otel_traces`. Parameterize them once:

```go
type exploreSource struct {
	Table    string            // fixed: "otel_traces" | "otel_logs"
	Window   func(from, to string) (sql string, args []any) // exact bounds (+ prune bounds for logs, §4.0)
	Profile  kvProfile
	Measures map[string]exploreMeasure // allowlist, keyed by the `measure` param
	ErrPred  string            // fixed SQL, no ?: traces StatusCode = 'STATUS_CODE_ERROR', logs SeverityNumber >= 17
}
```

| | traces (spec 05 §5) | logs (this spec) |
|---|---|---|
| Table | `otel_traces` | `otel_logs` |
| Window | `timeWindowConditions("Timestamp", …)` | §4.0 `<W>` (4 conditions) |
| Profile | `traceKVProfile` | `logKVProfile` |
| Error predicate | the quoted literal spec 05 §5.1/§5.3 already uses, kept as fixed Go text so its SQL doesn't change (it holds no `?`, so `inlineParams`' quote skipping is harmless; the no-quote rule binds only compiler output) | `SeverityNumber >= 17` (numeric literal) |
| Measures | `count`, `error_rate`, `avg`/`p50`…`p99`/`max` of `Duration` | §5.2 |
| Alias blacklist | `otel_traces` columns | §4's `otel_logs` list |
| Top-list extra columns | spans, error %, p50/p95/p99 ms | logs, error % |

Create-or-reuse (§0): if spec 05 PR 3 has landed, move its builders onto `exploreSource` in this
PR without changing their SQL text (its FakeDB tests prove it). If not, create the struct here
with only the logs source, and spec 05 PR 3 adds the traces one.

### 5.2 Log measures

| `measure` | needs `of=@k` | SQL |
|---|---|---|
| `count` | no | `count()` |
| `error_rate` | no | `countIf(SeverityNumber >= 17) / count()` |
| `unique` | yes | `uniq(nullIf(<A k>, ?))` with arg `''` (missing key isn't a value) |
| `avg`, `min`, `max`, `sum` | yes | `avg(toFloat64OrNull(<A k>))` etc. |
| `p50`, `p90`, `p95`, `p99` | yes | `quantile(0.NN)(toFloat64OrNull(<A k>))` |

Aggregates skip `NULL`, so non-numeric values and missing keys are ignored. A bucket where every
value is `NULL` yields `NULL` (gap). `of` without a measure that needs it is ignored; a measure
that needs it without `of` renders the form with "pick an attribute" and runs no query. Fill
policy as spec 05 §5.2: only `count` zero-fills.

### 5.3 Views

Step A, step B, top list and drill-down exactly as spec 05 §5.2–§5.3 with the substitutions in
§5.1. `group=status` renders bucket labels. The `(none)` group drills down with
`kvTerm(group, "", false)`. The volume chart (§3.2) stays above the analytics views.

## 6. Patterns (PR 4, gap L5)

### 6.1 `logFingerprintSQL`

One SQL expression `<FP>` over `Body`, used both to **group** (§6.3) and to **filter** (§6.2), so
a pattern's count and its filter always agree. It follows `fingerprintLogMessage`'s steps
(`handlers_pages_logs_errors.go:326-343`) and takes the regex sources from the same Go vars
(`reFpUUID.String()`, …, `reFpSpace.String()`) so the two can't drift by editing one list:

```
ifNull(nullIf(substringUTF8(trimBoth(
  replaceRegexpAll(                                   -- reFpSpace -> ' '
    replaceRegexpAll( … replaceRegexpAll(lowerUTF8(Body), ?, ?) … , ?, ?),   -- reFpUUID … reFpDouble, in Go's order
  ?, ?)), 1, 160), ?), ?)                             -- nullIf '' , ifNull '(empty message)'
```

Every regex and replacement is a `?` arg (18 args per occurrence), so the expression is
quote-free. `chEscape` doubles backslashes (`go/internal/store/params.go:90-92`), so `\b` reaches
RE2 intact. The replacements contain no `\`, so ClickHouse's `\0`–`\9` substitutions can't fire.

**It is not promised to equal `fingerprintLogMessage`**, and that function stays untouched (the
`/logs?analyze=1` output is captured, `get__logs__logsview_analyze`). Known divergences, all on
non-ASCII input: `lowerUTF8` vs `strings.ToLower` special cases, `TrimSpace` trimming Unicode
spaces where `trimBoth` trims only `' '`, and truncation at 160 **characters** here vs 160
**bytes** in Go. Characters are deliberate: a byte cut can split a UTF-8 sequence, and such a value
can't survive `tojson` and a URL, so its filter link would never match.

Doc comment: "stable contract: spec 01 monitors may store `pattern:` queries; changing this
expression changes what they match."

### 6.2 `pattern:` key

New `kvKind` `kvPattern`, added to `logKVProfile` in PR 4. Only a single `value_atom` is allowed
(wildcards, `*`, comparisons, ranges and IN lists are compile errors: "pattern takes one quoted
value"). `pattern:"<v>"` compiles to `(<prefilter> AND <FP> = ?)`:

- `<prefilter>` = `positionCaseInsensitiveUTF8(Body, ?) > 0` with the **longest ASCII fragment of
  `v` of at least 4 bytes** (first on ties): split `v` on the placeholders `<uuid>`, `<hex>`,
  `<hash>`, `<num>`, `<n>`, `<text>` and on spaces, and drop fragments with a non-ASCII byte.
  Every such fragment is a contiguous substring of `lowerUTF8(Body)`, so the prefilter never
  drops a matching row. **Except the tail of a truncated value:** when `v` is exactly 160
  characters, the cut may fall inside a placeholder (`…/items/<nu`, `'<tex`), and that tail isn't
  in the body. So for a 160-character `v`, discard the last fragment before picking. No
  qualifying fragment, or `v` equal to `(empty message)` (whose text isn't in the body), means
  no prefilter. Whether the prefilter actually saves regex work depends on ClickHouse
  short-circuiting `AND` (`short_circuit_function_evaluation`); unverified, and correctness
  doesn't depend on it.
- `-pattern:"<v>"` is `NOT (…)` of the same, which keeps rows the prefilter excludes. Correct,
  since those rows can't have the pattern.

`kvGroupExpr("pattern")` returns `<FP>`.

### 6.3 `viz=patterns`

Patterns cluster a sample of 10 000 logs (requirement §B4). Two steps:

```sql
-- step 1: time of the 10 000th newest matching log (reads Timestamp + the <Q> columns only)
SELECT Timestamp AS ts FROM otel_logs WHERE <W> [AND <Q>]
 ORDER BY ts DESC LIMIT 1 OFFSET 9999

-- step 2: clusters in the sample
SELECT <FP> AS pat, count() AS n, countIf(SeverityNumber >= 17) AS errs,
       topK(3)(ServiceName) AS svcs, max(Timestamp) AS last_ts, any(Body) AS example
  FROM otel_logs
 WHERE <W> [AND Timestamp >= parseDateTime64BestEffort(?, 9)] [AND <Q>]
 GROUP BY pat
 ORDER BY n DESC, pat
 LIMIT 50
```

Step 1 returns no row when fewer than 10 000 logs match; step 2 then runs over the whole window.
Selecting `Body` directly in an `ORDER BY … LIMIT 10000` would read every body in the window, which
is why the cutoff is found first. Ties at the cutoff may give a few more than 10 000 rows.

Table: pattern (monospace), count **in the sample** and share, error count, top services, last
seen, an example message in a `<details>`. The header says "newest 10 000 of N logs since
<cutoff>" (N from the volume chart). Per row, `+` (`kvAppend(q, kvTerm("pattern", pat,
false))`) and `−` (negated) links switch to `viz=list` over the **full** window. That is the
point: the volume chart then shows the pattern's trend, and counts there are full-window counts,
which the column header ("in sample") prepares for. No link when `pat` isn't valid UTF-8 (Go
`utf8.ValidString`) or `kvAppend` returns `ok=false`.

### 6.4 Trend

Two routes, no extra code: the volume chart after a `+` click, and `viz=timeseries&group=pattern`
(top-N patterns as series; step A runs `<FP>` over the whole window, so the `SETTINGS` caps from
§4 matter).

## 7. Go code and templates

| File | Content |
|---|---|
| `go/cmd/sobs/kvquery.go` (PR 1, PR 4) | `logKVProfile`, `kvField.EnumLabel`, status bucket enum; PR 4: `kvPattern`, prefilter fragment picker |
| `go/cmd/sobs/log_fingerprint_sql.go` (PR 4) | `logFingerprintSQL() (expr string, args []any)` |
| `go/cmd/sobs/explore_source.go` (PR 3) | `exploreSource`, step A/B/top-list builders (create-or-reuse, §5.1) |
| `go/cmd/sobs/handlers_log_explore.go` (PR 2–4) | `handleViewLogExplore`, the §4 and §6.3 builders, param parsing, view models (rune-safe truncation, sorted attrs, status labels/colours) |
| `go/cmd/sobs/page_window.go`, `urlmap_native.go` | create-or-reuse as in spec 05 §6 |
| `go/cmd/sobs/server.go` | one `s.route` line |
| `templates/logs_explore.html` (new) | layout as `traces_explore.html` (spec 05 §6): facets left, query box + volume chart + view right; `<datalist>`, `<details>` cheat sheet with every §2.2 row and the `@` rule |

Template rules as spec 05 §6: only Jinja-subset constructs already in `logs.html`, `traces.html`
or `metrics_anomaly.html`; numbers and truncation in Go; no new JS files or deps. Compile errors
and chDB errors render with `error_msg` and HTTP 200; a compile error runs no query.

## 8. Tests

1. **Unit** (`kvquery_test.go`, extend spec 05's tables): one case per §2.2 row with exact SQL
   and args, the `@` rule in both profiles (`@level:warn` → `LogAttributes[?]`, `level:warn` →
   bucket `4`), every status synonym, `status:unset` → bucket `0`, an unknown status listing
   the allowed values, `trace_id` lower-casing, `EnumLabel` round trip (§2.3), `kvGroupExpr`
   rejecting ids. PR 4: `pattern:` compile shapes (with and without prefilter,
   `(empty message)`, non-ASCII-only, wildcard error), the fragment picker (including the
   160-character last-fragment rule), and an **exact-string** test of `logFingerprintSQL`'s
   output (§2.5 stability).
2. **Fuzz seeds:** run `FuzzCompileKV` against both profiles (a loop inside the target); add
   `FuzzKVTermRoundTrip` cases for `status` labels and, in PR 4, for `pattern` (`kvTerm` must
   produce text that compiles to a `<FP> = ?` whose last arg is the value).
3. **FakeDB handler tests** rendering the real template: list with `cols`, `sort=asc`, volume
   total = sum of buckets, facets (bucket `0` hidden), context and trace links, compile error →
   no DB call, chDB error → `error_msg`, POST → 405; PR 3 each measure with/without `of`;
   PR 4 sampled and unsampled headers, no link for invalid UTF-8. Assert no user value appears in
   SQL text.
4. **chdb test** (`//go:build chdb`, `log_explore_chdb_test.go`, plus a **`Dockerfile.ci` line**).
   Insert ~20 logs through `insertRowsNormalized` (so the `TimestampTime` default is exercised):
   every severity number, `SeverityText` `NOTICE` and `WARNING`, mixed-case trace ids, empty and
   non-empty `ResourceAttributes`, attributes named `level` and `status`, both HTTP semconv
   names, values with `%`, `_`, `'`, `?`, `\`, numbers stored as strings, an empty body, a body
   over 160 characters with multi-byte characters, a body with a UUID, hex and quoted strings,
   rows sharing a timestamp, one row 0.4 s into the window's last second, and (PR 4) a body
   whose fingerprint is cut at 160 characters **inside a placeholder** with that tail as the
   longest fragment (e.g. 150 characters of `x` words then `/items/12345`). Then:
   - exact `Body` (or row index) sets for ~25 queries, one per §2.2 row, including
     `@level:warn` vs `level:warn` and `-@x:>=5` keeping keyless rows;
   - `countIf(TimestampTime != toDateTime(Timestamp)) = 0`; the 0.4 s row is in the window;
   - every §4 builder's shape; volume sum = list count for a window holding all rows;
   - PR 3: every measure, `unique` ignoring missing keys, `(none)` group;
   - PR 4: for **every** pattern step 2 returns, `count()` with `<W>`, the same cutoff and the
     compiled `pattern:"<pat>"` equals its `n` (group/filter agreement, the invariant that matters), and the
     prefilter never changes a count (compare with and without it).
   - One query with the `SETTINGS` suffix to prove it parses.

Coverage floor 85.0 %: tests 1–3 must cover the new code without the chdb test.

## 9. Performance

- Default window **1h**, 7-day cap, `service:` first in the cheat sheet (sort-key prefix), `<W>`'s
  pruning bounds (§4.0), no `COUNT(*)` (the volume chart is the count), facets in one scan.
- `Body` is read by free text, the list and patterns. `LogAttributes` (a Map) is read by the
  list (attributes panel), facets and attribute filters; it's the main cost, as `SpanAttributes`
  is for spec 05.
- `<FP>` runs 8 regex passes per row. Bounded by the 10 000-row sample in `viz=patterns`; over
  the full window for `pattern:` filters (prefilter first) and `group=pattern`, where the
  `SETTINGS` caps apply.
- Same unverified-enforcement caveat for `max_execution_time`/`max_memory_usage` as spec 05 §8;
  map both errors to "query too heavy, narrow the time window or add service:…".
- ponytail: no cache, no `SAMPLE`. Add only after a request-log line shows a slow explorer page.

## 10. Golden-corpus plan (PR 5, batched)

In spec 03 §9's single re-capture PR:
- An "Open in explorer" link in the `/logs` filter form. It translates only the structured
  filters: selected services → `service:(a OR b)`, selected levels → `status:(…)` via the
  synonym table (unknown levels dropped), `trace_id` → `trace_id:x`, plus `from_ts`/`to_ts`. The
  regex `q`, `sql` and event filters aren't carried (different syntax).
- A `logs_help.html` paragraph with `key:value` examples and the `@` rule.
- An `aiActionPageTemplates` entry for `/logs/explore`.
- Expected changed captures: every `get__logs*` case (17 `/logs` cases plus `get__logs_help`)
  and `get__api_ai_helper_actions_manifest`. Nothing else.

`/logs` itself is unchanged otherwise. Its regex search, SQL `WHERE` and Query Statistics stay.

## 11. Deferred

| Item | Why deferred / what it needs |
|---|---|
| `*:term` over all attribute values | `arrayExists(v -> positionCaseInsensitiveUTF8(v, ?) > 0, mapValues(LogAttributes))` is easy to compile, but it reads every map; add when asked |
| Exact `SeverityText` matching | Buckets cover the standard statuses. A `severity_text` reserved key is one profile line |
| `tag:` key / SOBS tags as facets | Tags live in `sobs_record_tags` keyed by a record id. `/logs`' own `has_tag()` never matches (gap **L15**), so don't copy its expression; a `tag:` key needs `lower(hex(MD5(…)))` and a chdb test that proves the id |
| Value autocomplete, facet "N distinct", numeric facet sliders | As spec 05 §10 |
| Multiple queries + formulas, timeshift, rollups | `[must]`, but large; `error_rate` covers the common ratio |
| More than one group-by key; pie, tree map | One key covers the main use |
| Pattern inspector, per-pattern sparkline in the table, grok rule from a pattern | Spec 09 (pipelines) owns grok |
| Volume chart on `/logs` itself | Changes all 17 captured `/logs` cases; the explorer link (PR 5) is cheaper |
| Pruning bounds (§4.0) in `handleViewLogs` | Expected byte-neutral in the structured-filter branch. In the raw-SQL branch chDB errors echo the query text into the captured `get__logs__logsrich_sql_exec_error` (comment at `handlers_pages.go:2498-2501`), so leave that branch alone or re-capture |
| Export a view to a dashboard | Spec 04 §5.4 path with `unhex` literal inlining, once that helper exists |
| Saved views in the saved-reports UI | `/api/reports*` is captured; the URL is the state |

## 12. Acceptance criteria

**PR 1:** `logKVProfile` and `kvField.EnumLabel` exist with §8.1/§8.2 tests green, the `@` rule
holds in both profiles, and the chdb semantic test passes with a `Dockerfile.ci` line. No handler
changes. Replay green without re-capture.

**PR 2:** `/logs/explore` shows the volume chart (exact total in the header), the list with
`cols`, attributes, trace and context links, `sort`, pagination, facets with +/− links that
round-trip through `kvTerm`, and key autocomplete. Logs nav highlighted on full load and after
boosted navigation. `git diff --stat main -- templates/` lists only `logs_explore.html`. Replay
green without re-capture. Coverage ≥ 85 %. Screenshots (light, dark, narrow).

**PR 3:** every §5.2 measure in `viz=timeseries` (grouped and ungrouped) and `viz=toplist`, with
drill-down and drag-zoom working in a browser. If spec 05 PR 3 had landed, its tests are
unchanged and green on `exploreSource`.

**PR 4:** `viz=patterns` with sample header and +/− links, `pattern:` filters, `group=pattern`;
the chdb group/filter agreement assertion passes for every returned pattern.

**Manual check (PR 2–4):** POST OTLP logs to `/v1/logs` with `severityText` `warning` and
`ERROR`, an attribute `http.response.status_code`, a resource `k8s.pod.name`, and repeated
bodies that differ only in a number. Then `status:warn` finds the `warning` logs,
`@http.status_code:>=500` matches (alias), `@k8s.pod.name:*` matches (merged resource attrs), the
facet `+` narrows the list, `viz=toplist&group=service&measure=error_rate` ranks services, and
`viz=patterns` shows one pattern with `<n>` whose `+` link shows only those logs and their trend.
