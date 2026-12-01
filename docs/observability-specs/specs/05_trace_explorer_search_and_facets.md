# Spec 05 — Trace explorer: `key:value` search, trace list, facets, group-by views

Covers gap rows **T5** (trace explorer: trace-level list; filter by duration, status, kind, any
attribute, numeric ranges) and **T6** (facets with value counts; group-by timeseries, top list,
table). It also defines the shared **`key:value` query compiler** that `03_GAP_MATRIX.md` §7
asked for. Spec 06
(logs) and spec 01's reserved `log.query` field reuse it. Priority **P1**. Effort M.

Requirements: `01_REQUIREMENTS.md` §A3. SOBS today: `/traces` is a span list
filtered by service, trace id, time and a regex on `SpanName` only (`handleViewTraces`,
`handlers_pages.go:2828-2942`, condition list `:2857-2868`). No duration, status, kind or
attribute filter, no trace-level rows, no facets, no group-by.

## 0. Shape of the change

| PR | Content | Golden re-capture |
|---|---|---|
| **PR 1** | `go/cmd/sobs/kvquery.go`: parser + compiler + the trace field profile. Pure Go, no route. Unit, fuzz-seed and chdb tests | **None** (no handler uses it yet) |
| **PR 2** | New route `/traces/explore`: query box, scope toggle, span list **or** trace list, extra columns, facet panel, key autocomplete | **None.** Same pattern as spec 03 §2: path under `/traces/`, rendered with endpoint `view_traces`. Only new templates in `git diff --stat main -- templates/` |
| **PR 3** | Visualizations on the same route: `viz=timeseries` and `viz=toplist` (bar chart plus a table), one group-by key, measures, click-drag zoom | **None** |
| **PR 4** (batched) | Link from `/traces` (form footer: "Open in explorer", passing `service`/`from_ts`/`to_ts`), a `traces_help.html` paragraph, `aiActionPageTemplates` entry | Yes. Join spec 03 §9's single re-capture PR |

All PRs are zero-DDL and read only `otel_traces` and `sobs_log_attr_keys`.

**Look and layout** (query bar, facet rail, volume strip, row styling, side panel) are
[spec 11](11_ui_kit_and_explorer_layout.md). If its PR 1 has merged, call `ui_assets()` and use
its macros and `sobs-*` classes from the start; §5.3's inline zoom JS is then
`SOBS.ui.zoomToWindow`.

**Ordering.** PR 1 first, since PRs 2 and 3 depend on it. Spec 06 PR 1 (log profile) can start
once PR 1 has merged. Spec 06 PR 3 shares this spec's PR 3 builders through `exploreSource`
(spec 06 §5.1): whichever lands second refactors onto the struct the first created.
The explorer works before T18 (spec 02 PR A). Until then `kind:server` matches almost nothing,
because `SpanKind` comes from a `span.kind` attribute (`otlp_ingest.go:349`). The help text says
so, and `scope=entry` uses `entrySpanPredicate` (spec 03 §3.1), which falls back to root spans.

## 1. Requirements §A3 `[must]` coverage

| Requirement `[must]` (A3) | This spec | Notes |
|---|---|---|
| Free text + `key:value` over any span tag; reserved attrs without `@`, custom with `@` | ✅ §2 | Bare `key:value` with an unknown key is an attribute lookup, so `http.route:/x` and `@http.route:/x` are the same |
| `AND`/`OR`/`-`, wildcards, numeric comparisons and ranges | ✅ §2 | `?` single-char wildcard not supported |
| Autocomplete of keys and values | 🟡 keys (§3.4, native `<datalist>`); values come from facets | Value autocomplete per key needs a query per keystroke, so it's deferred |
| Facets with distinct values + counts, click to filter | ✅ §3.3 | Top 5 values for 8 fixed facets + up to 5 user-chosen attribute keys |
| Add any attribute as a list column | ✅ §3.2 (`cols=`, up to 5) | |
| List, timeseries, top list, table; count / percentiles of duration | ✅ §3.2, §5 | One group-by key (multi-dimension trace groups are `[optional]`). The top list and the table are one view |
| Click-drag zoom; list the spans behind a range | ✅ §5.3 | |
| Saved searches; time presets | 🟡 the URL holds the full state, presets via `range` | Saved-report integration deferred (§10). The `/api/reports*` routes are captured |
| Live search (last 15 min) | ✅ exists (`/tail`) | Not touched |
| Trace-level list (one row per trace) | ✅ §3.2 `list=traces` | Gap T5 asks for it explicitly |
| `[optional]` span-type scoping entry/root/all | ✅ cheap: `scope=all` or `scope=entry` | Reuses `entrySpanPredicate` |
| `[optional]` multi-dimension trace groups, `parent()` group-by, automatic tag outliers, patterns | ❌ | Out of scope |

## 2. Query language and compiler (PR 1)

### 2.1 Grammar

```
query    := or_expr?                          -- empty query = no condition
or_expr  := and_expr ( "OR" and_expr )*
and_expr := unary ( "AND"? unary )*           -- juxtaposition = AND
unary    := ( "-" | "NOT" ) unary | primary
primary  := "(" or_expr ")" | term
term     := key ":" value | text
key      := "@"? KEYCHARS                     -- [A-Za-z0-9_.\-/]+
value    := "*"                               -- key exists
          | "(" value_atom ( "OR" value_atom )* ")"   -- IN list, ≤ 100 atoms
          | (">" | ">=" | "<" | "<=") NUMBER
          | "[" NUMBER "TO" NUMBER "]"        -- inclusive
          | value_atom
value_atom := QUOTED | WORD                   -- WORD may contain "*" wildcards and ":"
text     := QUOTED | WORD
```

- `OR`, `AND`, `NOT`, `TO` are operators only in upper case. Lower-case `or` is a word. (SOBS
  choice: the requirements name the operators but not their case rules.)
- Precedence: `-`/`NOT` > `AND` > `OR`. `a b OR c` is `(a AND b) OR c`. That is why appending a
  term to an existing query must go through `kvAppend` (§2.4), never string concatenation.
- A `WORD` ends at whitespace or `)`. Everything after the **first** `:` belongs to the value,
  so `@http.url:https://x/y` needs no escaping. `QUOTED` is `"…"` with `\"` and `\\` escapes.
- A term is `key:value` only when the text before the first `:` is a valid `KEYCHARS` key
  (optionally `@`-prefixed). Otherwise the whole word is free text. Trap, stated in the cheat
  sheet: a bare `https://x` parses as key `https`, value `//x`, so quote URLs searched as free
  text (`"https://x"`).
- `*` is a wildcard only in an unquoted `WORD`. Inside `QUOTED` it is a literal character, and
  `"*"` is the literal value `*`, not the exists operator. `kvTerm` relies on this.
- `NUMBER` is a finite decimal, `-?[0-9]+(\.[0-9]+)?`: no exponent, `NaN` or `Inf`. A duration
  whose nanoseconds overflow int64 is a compile error.
- A leading `-` only negates at the start of a term (`-service:api`). `@http.status_code:-1` is
  the value `-1`.
- Limits: query ≤ 2048 bytes, ≤ 64 terms, nesting depth ≤ 16, IN list ≤ 100 atoms. Exceeding
  any limit is a compile error.

### 2.2 Semantics (trace profile)

`<A k>` is the attribute expression for key `k` (§2.3). Every user string becomes a `?` arg.

| Input | SQL fragment | Notes |
|---|---|---|
| `checkout` / `"two words"` | `(positionCaseInsensitiveUTF8(SpanName, ?) > 0 OR positionCaseInsensitiveUTF8(StatusMessage, ?) > 0)` | Case-insensitive substring. `*` in free text is stripped (words are already substrings). Free text doesn't search attribute values; use `@k:*v*` |
| `service:api` | `ServiceName = ?` | Values are case-sensitive (SOBS choice; equality keeps the sort-key prefix usable) |
| `service:api*` | `ServiceName LIKE ?` with arg `api%` | `*` → `%`. Literal `%`, `_`, `\` escaped with `\` |
| `service:(a OR b)` | `ServiceName IN (?, ?)` | Any atom with `*` turns the list into OR-ed `LIKE`s |
| `-service:api`, `NOT service:api` | `NOT (ServiceName = ?)` | |
| `resource:"GET /x"` (aliases `resource_name`, `name`, `operation`) | `SpanName = ?` | |
| `status:error` | `StatusCode = ?` with arg `STATUS_CODE_ERROR` | Enum: `error`, `ok`, `unset` (case-insensitive input). Anything else is a compile error that lists the allowed values |
| `kind:server` | `SpanKind = ?` with arg `SERVER` | Enum: `server`, `client`, `producer`, `consumer`, `internal` |
| `trace_id:ABC…`, `span_id:…`, `parent_id:…` | `TraceId = ?` (arg lower-cased) | Lower-cased like `handleViewTraces` (`:2837`). `parent_id:""` finds root spans |
| `env:prod` | `<fieldEnv> = ?` | `<fieldEnv>` = `if(mapContains(ResourceAttributes, ?), ResourceAttributes[?], ResourceAttributes[?])` with fixed args `deployment.environment.name`, `deployment.environment.name`, `deployment.environment`. OTel semconv renamed the key; accept both. Build it with `svcTagEnvExpr("ResourceAttributes")` from spec 10 §3.1 (`svctag_sql.go`; create it if spec 10 PR 1 hasn't), so the `env` selector and this term are one expression |
| `version:1.4.2` | `ResourceAttributes[?] = ?` (first arg `service.version`) | `svcTagVersionExpr`, spec 10 §3.1 |
| `duration:>250ms`, `duration:[1s TO 5s]` | `Duration > ?` with an int64 ns arg | Units `ns`, `us`/`µs`, `ms`, `s`, `m`, `h`. **A bare number is an error** ("add a unit"). `Duration` is stored in ns but SOBS pages show ms, so any default unit would surprise someone. Wildcards and `*` are errors |
| `@http.route:/checkout`, `http.route:/checkout` | `<A http.route> = ?` | Unknown bare keys are attributes. Requirement A3: `key:value` searches "any span tag", and OTLP has no tag/attribute split |
| `@http.route:*` | `mapContains(SpanAttributes, ?)` | With an alias pair (§2.3), `(mapContains(SpanAttributes, ?) OR mapContains(SpanAttributes, ?))` |
| `-@http.route:/x` | `NOT (<A> = ?)` | Includes spans without the key (SQL `NOT` over the Map's `''` default). SOBS choice, stated in the help text |
| `@http.status_code:>=500`, `@x:[400 TO 499]` | `ifNull(toFloat64OrNull(<A>) >= ?, 0)`, `ifNull(toFloat64OrNull(<A>) BETWEEN ? AND ?, 0)` | Non-numeric or missing values never match. The `ifNull(…, 0)` matters: a bare `NULL` under `NOT` would also drop keyless spans from `-@x:>=500`, contradicting the `-@k:v` rule above. Only numeric comparisons can produce `NULL` (Map lookups return `''`) |
| `@k:""` | `<A> = ?` with arg `''` | Matches spans without the key |

Reserved keys are matched case-insensitively (`Service:` = `service:`). `@k` **always** compiles
to the attribute lookup, even when `k` is reserved (`@service:x` → `<A service>`); only bare
keys can be reserved (amended by spec 06 §2.1, which needs `@level`/`@status` to reach log
attributes). Comparisons or ranges on
string fields (`service:>a`) and wildcards on enum, id or duration fields are compile errors.

### 2.3 Attribute expressions and semconv aliases

OTLP ingest stores `SpanAttributes = merge(resource, scope, span attrs)`
(`otlp_ingest.go:340,351`), so one map lookup covers resource attributes too. `<A k>` is
`SpanAttributes[?]` with arg `k`.

`handleViewTraces` already reads the old and new HTTP semconv names (`attrGet(attrs,
"http.method", "http.request.method")` and the next two lines, `handlers_pages.go:2901-2903`).
The compiler uses the same three pairs in **both** directions:

| Key typed | Also read |
|---|---|
| `http.method` | `http.request.method` |
| `http.url` | `url.full` |
| `http.status_code` | `http.response.status_code` |

For an aliased key, `<A k>` = `if(mapContains(SpanAttributes, ?), SpanAttributes[?], SpanAttributes[?])`
with args `k, k, alias`. ponytail: three pairs, the ones the existing page uses; extend the map
when a user asks.

### 2.4 API

**Amended by spec 09 §5.1:** build `compileKV` as `parseKV(q) (*kvExpr, error)` plus a SQL
emitter, so spec 09's Go evaluator `matchKV` (ingest-time filters) shares one parser and AST.
If this PR has already merged, spec 09 PR 2 does the split, and every `compileKV` test must
pass unchanged.

**As built:** PR 1 already did the split. `parseKV` and the AST are in `kvquery_parse.go`; the
SQL emitter is in `kvquery.go`. `matchKV` is still spec 09 PR 2's.

```go
// go/cmd/sobs/kvquery.go

// kvField is a reserved key. Expr is fixed SQL from Go code and may hold `?` whose args are
// FieldArgs (e.g. a map key); it never contains a quote character.
type kvField struct {
	Expr      string
	FieldArgs []any
	Kind      kvKind            // kvString | kvEnum | kvID | kvDuration
	Enum      map[string]string // lower-cased input -> stored value (status, kind)
	// Spec 06 §2.3 adds EnumLabel map[string]string (stored -> canonical spelling) for
	// many-to-one enums (log status synonyms); nil means "reverse of Enum, which must be 1:1".
}

// kvProfile describes one signal. Spec 06 adds a log profile, PR 1 ships only traceKVProfile.
type kvProfile struct {
	Reserved map[string]kvField // lower-cased key (aliases listed separately) -> field
	AttrMap  string             // "SpanAttributes"; fixed column name
	FreeText []string           // fixed column names searched by bare words
}

// compileKV parses q and returns a parenthesized boolean SQL fragment and its args, or "" when
// q is blank. Errors carry a 1-based byte position: "position 14: expected a value after 'service:'".
func compileKV(q string, p kvProfile) (sql string, args []any, err error)

// kvGroupExpr returns the SQL expression for a group-by key (reserved or @attr), for PR 3.
// Not groupable: duration (numeric) and trace_id/span_id/parent_id (one group per span or
// trace would build a huge hash table on a 1 GB box).
func kvGroupExpr(key string, p kvProfile) (expr string, args []any, err error)

// kvTerm renders key:value as query text that compileKV parses back to exactly `<expr> = ?`
// with arg value. Quotes the value when it is empty, contains whitespace, ( ) " \ *, starts
// with - or a comparison char or [, or equals an operator word. A quoted * is literal (§2.1).
// For enum keys (status, kind) the caller passes the input spelling from the reverse enum map.
func kvTerm(key, value string, negate bool) string

// kvAppend ANDs term onto q: returns term when q is blank, else "(" + q + ") " + term. Always
// parenthesize: "status:error OR kind:server" + "service:x" must narrow, not become
// "status:error OR (kind:server AND service:x)". Every link that adds a filter (facet +/−,
// top-list rows, timeseries drill-down) uses it. It compiles the result with p and returns
// ok=false when that fails (a limit such as 2048 bytes or depth 16 exceeded); the caller then
// renders the value without a link.
func kvAppend(q, term string, p kvProfile) (string, bool)
```

**Output contract** (enforced by tests, §7):
1. The SQL contains no `'`, `"`, `` ` ``, `;` and no `--` or `/*`. Every value is a `?` arg.
   This matters because `inlineParams` (`go/internal/store/params.go:14-45`) substitutes `?`
   client-side and skips `?` inside quoted literals. A compiler that emitted a quote could shift
   every later arg.
2. `strings.Count(sql, "?") == len(args)`, and args are in text order.
3. Parentheses are balanced, and the fragment is wrapped in one outer pair, so callers can
   `AND` it safely.
4. Output is deterministic for the same input.

## 3. `/traces/explore` (PR 2)

### 3.1 Route, nav, window

- `s.route("/traces/explore", s.handleViewTraceExplore)` next to `/traces` (`server.go:282`).
  The path isn't in `go/testdata/manifest.json`. Check with `grep -c '"/traces/explore' go/testdata/manifest.json`,
  which must print `0` (checked when this spec was written: `0`; the manifest has only `/traces`
  and `/traces/help` under `/traces`).
- Render with `s.renderPageReq(w, r, "traces_explore.html", "view_traces", ctx)`, with a
  comment saying why (spec 03 §2: highlight without editing `base.html`).
- `url_for` name `view_trace_explore` goes in `urlmap_native.go`'s `init()`. Create the file if
  spec 03 hasn't.
- Method guard: anything other than GET/HEAD gets 405 with `Allow: GET, HEAD`. The path isn't in
  `rawRouteAllow`.
- Not in `aiActionPageTemplates` until PR 4.
- Window: reuse `pageWindow`/`seriesBounds` (spec 03 §3.5, spec 04 §2.2: `range`
  `15m|1h|4h|24h|7d`, default **1h**, `from_ts`/`to_ts` win, 7-day length cap, step ≤ 180
  buckets). Create them in `page_window.go` if neither spec 03 nor spec 04 has landed. Filter
  with `timeWindowConditions("Timestamp", …)` and `normalizeChTimestampTime` bounds.

### 3.2 URL params and list views

| Param | Values | Default |
|---|---|---|
| `q` | query text (§2) | empty |
| `scope` | `all`, `entry` (adds `entrySpanPredicate`) | `all` |
| `viz` | `list`, `timeseries`, `toplist` (PR 3) | `list` |
| `list` | `spans`, `traces` | `spans` |
| `sort` | `ts`, `duration` | `ts` (newest first) |
| `cols` | comma list of ≤ 5 attribute keys (`@` optional) | empty |
| `facets` | comma list of ≤ 5 extra attribute keys | empty |
| `limit`, `offset` | `parseLimit(r, 50)` then capped at **500** (`parseLimit` alone allows 5000, `query_filters.go:30`; 500 also bounds trace step 2's `IN` list), `parseOffset` | 50, 0 |
| `group`, `measure`, `top` | PR 3 (§5) | |

Unknown enum values fall back to the default. The raw param never reaches SQL. Keys in `cols` and
`facets` go through the same `KEYCHARS` check as the parser and are args, never spliced.

**`list=spans`** shows one row per matching span: time, service, name, kind, duration (ms), status
(+ `StatusMessage` as a tooltip), and the `cols` values. Each row links to
`url_for('view_traces', trace_id=…)` (existing waterfall, `buildTraceDetail`). No total count:
fetch `limit + 1` rows and show "Next" when the extra row is there. That's one scan instead of two.

**`list=traces`** shows one row per trace with **at least one** matching span: start time, root
service, root name, trace duration, span count, error-span count, service count, matched-span
count. When the trace's root span isn't stored or falls outside the padded window, show the
earliest span's service and name with a muted "(no root)". `sort=duration` sorts by the
**slowest matching span** (step 1 can't know trace duration). The column header says so.

### 3.3 Facet panel

Left column, computed for the current `q`, `scope` and window. A facet's own filter is included,
so after `service:api` the service facet shows only `api` (SOBS choice, the simplest single
scan). Fixed facets, in order: `service`, `status`, `kind`, `resource`, `env`,
`version`, `@http.status_code`, `@http.method` (both aliased, §2.3). Then the keys from
`facets=`. For each facet, the top 5 non-empty values with counts. Each value has a **+** link
(`kvAppend(q, kvTerm(key, v, false))`) and a **−** link (`kvTerm(key, v, true)`), keeping the
other params. `status` values show as `error`/`ok`/`unset` (reverse of the enum map). A stored
value outside the enum map (possible for `kind` before T18, since it comes from a free-form
attribute) and a value for which `kvAppend` returns `ok=false` render as count only, with no
links. Links are rendered only when the current `q` compiled.

A small form under the facets adds a key to `facets=` (`<input list="kv-keys">`, §3.4).

### 3.4 Key autocomplete

`<datalist id="kv-keys">` holds the reserved keys plus `@<key>` for the attribute key catalog,
which OTLP ingest already maintains for spans:

```sql
SELECT DISTINCT AttrKey FROM sobs_log_attr_keys FINAL
 WHERE RecordType IN ('span', 'resource') AND IsDeleted = 0
 ORDER BY AttrKey LIMIT 2000
```

(`rememberAttrKeys(…, "span")` / `"resource"`, `otlp_ingest.go:416-417`; capped by
`SOBS_LOG_ATTR_KEYS_MAX`, default 20000, `ingest_attr_keys.go:20`. Log ingest also records
`resource` keys (`otlp_ingest.go:275`), so a few suggested keys may exist only on logs. That's
harmless: the query just matches nothing.) The query `<input>` uses
`list="kv-keys"`. Native datalist only completes the whole field, which is fine for the first
key. Better completion is deferred (§10). Below the input, a collapsed `<details>` cheat sheet
shows every row of §2.2 as an example.

## 4. SQL (PR 2)

Notation as in spec 03 §4: `<W>` = exact window on `Timestamp`, `<E>` = `entrySpanPredicate`
(only when `scope=entry`), `<Q>` = `compileKV` output (omitted when empty). **No alias equals an
`otel_traces` column name.** Arg order = text order. Build each query in one function that
appends text and args together, returning `(sql, args)`. The sketches are **not**
pre-verified against chDB; the chdb test (§7) decides.

### 4.1 Span list

```sql
SELECT Timestamp AS ts, TraceId AS tid, SpanId AS sid, SpanName AS name, ServiceName AS svc,
       SpanKind AS kind, Duration AS dur_ns, StatusCode AS status, StatusMessage AS status_msg
       [, <A k1> AS c1, … , <A k5> AS c5]
  FROM otel_traces
 WHERE <W> [AND <E>] [AND <Q>]
 ORDER BY ts DESC, sid | dur_ns DESC, sid   -- sid tiebreak keeps OFFSET paging stable
 LIMIT ? OFFSET ?                     -- limit + 1
```

### 4.2 Trace list (two queries)

```sql
-- step 1: which traces match (page of trace ids)
SELECT TraceId AS tid, min(Timestamp) AS first_ts, max(Duration) AS max_ns, count() AS matched
  FROM otel_traces
 WHERE <W> [AND <E>] [AND <Q>]
 GROUP BY TraceId
 ORDER BY first_ts DESC, tid | max_ns DESC, tid
 LIMIT ? OFFSET ?                     -- limit + 1

-- step 2: whole-trace stats for those ids (skip when step 1 is empty)
SELECT TraceId AS tid,
       min(Timestamp)                                                        AS start_ts,
       max(toUnixTimestamp64Nano(Timestamp) + toInt64(Duration))
         - min(toUnixTimestamp64Nano(Timestamp))                             AS trace_ns,
       count()                                                               AS span_count,
       countIf(StatusCode = 'STATUS_CODE_ERROR')                             AS err_count,
       uniqExact(ServiceName)                                                AS svc_count,
       countIf(ParentSpanId = '')                                            AS root_count,
       argMinIf(ServiceName, Timestamp, ParentSpanId = '')                   AS root_svc,
       argMinIf(SpanName, Timestamp, ParentSpanId = '')                      AS root_name,
       argMin(ServiceName, Timestamp)                                        AS first_svc,
       argMin(SpanName, Timestamp)                                           AS first_name
  FROM otel_traces
 WHERE TraceId IN (?, …) AND <W padded by 1 h on both sides>
 GROUP BY TraceId
```

Go joins step 2 rows onto the step 1 order. Use `root_*` when `root_count > 0`, else `first_*`
plus "(no root)". The 1 h pad lets a trace that starts just before `from` show its real root and
duration. `otel_traces` is partitioned by day (`schema.sql:51`), so the pad rarely reads another
partition. ponytail: traces longer than the pad are truncated; the pad is a named constant.

### 4.3 Facets (one scan)

```sql
SELECT fi, fv, count() AS n
  FROM (SELECT arrayJoin([
                 (toUInt8(1), toString(ServiceName)),
                 (toUInt8(2), toString(StatusCode)),
                 (toUInt8(3), toString(SpanKind)),
                 (toUInt8(4), toString(SpanName)),
                 (toUInt8(5), <fieldEnv>),
                 (toUInt8(6), ResourceAttributes[?]),          -- service.version
                 (toUInt8(7), <A http.status_code>),
                 (toUInt8(8), <A http.method>)
                 [, (toUInt8(9), SpanAttributes[?]) …]       -- facets=
               ]) AS pair,
               pair.1 AS fi, pair.2 AS fv
          FROM otel_traces
         WHERE <W> [AND <E>] [AND <Q>])
 WHERE fv != ''
 GROUP BY fi, fv
 ORDER BY fi, n DESC
 LIMIT 5 BY fi
```

`toString` gives every tuple the same `(UInt8, String)` type. Without it, `LowCardinality(String)`
and `String` elements may fail to find a common array type. The facet index → label mapping lives
in Go. Args: the facet-key args (they appear first in the text), then window, scope and query
args.

### 4.4 Key catalog

The §3.4 query. It only reads `sobs_log_attr_keys`. Its fixed `RecordType` literals sit outside
the compiler, so contract §2.4 rule 1 doesn't apply to them.

Queries per page load: list view 3 (list or trace step 1, facets, key catalog), +1 for trace
step 2.

## 5. Visualizations (PR 3)

### 5.1 Params

| Param | Values | Default |
|---|---|---|
| `group` | a reserved key except `duration`, or an attribute key (`kvGroupExpr`) | none |
| `measure` | `count`, `error_rate`, `avg`, `p50`, `p75`, `p90`, `p95`, `p99`, `max` | `count` |
| `top` | `5`, `10`, `25` | `10` |

Measure expressions come from a Go allowlist: `count()`, `countIf(StatusCode =
'STATUS_CODE_ERROR') / count()`, `avg(Duration)`, `quantile(0.NN)(Duration)`, `max(Duration)`.
Durations are converted to ms in Go.

### 5.2 Timeseries

```sql
-- step A (only with group): top groups over the exact window
SELECT <G> AS grp, count() AS n
  FROM otel_traces WHERE <W> [AND <E>] [AND <Q>]
 GROUP BY grp ORDER BY n DESC LIMIT ?

-- step B: floored window (seriesBounds), restricted to step A's groups
SELECT toUnixTimestamp(toStartOfInterval(Timestamp, INTERVAL ? SECOND)) AS bucket_s,
       [<G> AS grp,] <measure> AS v
  FROM otel_traces
 WHERE <W floored> [AND <E>] [AND <Q>] [AND <G> IN (?, …)]
 GROUP BY bucket_s [, grp]
 ORDER BY bucket_s [, grp]
```

`<G>` appears twice in step B (SELECT and IN), so its args appear twice, in text order. An empty
group value renders as `(none)` (spans without the key). It stays in the chart, because hiding
it would misstate the totals. Fill: `count` zero-fills, every other measure leaves gaps (`null`,
`connectNulls: false`). Use `bucketAxis` (`page_window.go`, spec 03 §3.5) plus a fill policy. One ECharts line chart,
one series per group, legend on.

### 5.3 Top list + table

```sql
SELECT <G> AS grp, count() AS n, countIf(StatusCode = 'STATUS_CODE_ERROR') AS errs,
       quantiles(0.5, 0.95, 0.99)(Duration) AS lat_ns, <measure> AS v
  FROM otel_traces WHERE <W> [AND <E>] [AND <Q>]
 GROUP BY grp ORDER BY v DESC LIMIT ?
```

A horizontal bar chart of `v`, then a table: group, spans, error %, p50/p95/p99 ms, measure. Each
group cell links to `viz=list` with `q = kvAppend(q, kvTerm(group, value, false))`. The `(none)`
group uses `kvTerm(group, "", false)`, which compiles to `<expr> = ?` with arg `''` and matches
spans without the key. `viz=toplist` without `group` renders the form with "pick a group-by key" and runs no
query.

**Click-drag zoom and drill-down** (inline JS, ~20 lines, in the template):
- ECharts `toolbox.feature.dataZoom` (x only). On `datazoom`, read the selected
  `startValue`/`endValue` and navigate to the same URL with `from_ts`/`to_ts` set (ISO UTC).
- On timeseries `click`, navigate to `viz=list` with `from_ts = bucket`, `to_ts = bucket + step`
  and, when grouped, the group's drill-down query. The JS can't call Go's `kvTerm`/`kvAppend`,
  so the server precomputes `drill_q` per series (including `(none)`; empty when `kvAppend`
  returned `ok=false`) and ships it in the `| tojson` payload. The JS only builds the URL with
  `URLSearchParams`.

## 6. Go code and templates

| File | Content |
|---|---|
| `go/cmd/sobs/kvquery_parse.go` (PR 1) | lexer, parser (recursive descent over §2.1), AST, `parseKV` |
| `go/cmd/sobs/kvquery.go` (PR 1) | compiler, `traceKVProfile`, semconv alias map, `kvGroupExpr`, `kvTerm`, `kvAppend`, duration-unit parser |
| `go/cmd/sobs/handlers_trace_explore.go` (PR 2/3) | `handleViewTraceExplore`, one builder func per query in §4/§5 returning `(sql, args)`, param parsing and allowlists, facet label map, row → view-model mapping (ms, `—` for NaN/null) |
| `go/cmd/sobs/apm_sql.go` | `entrySpanPredicate`, only if spec 01/03 hasn't created it |
| `go/cmd/sobs/page_window.go` | only if spec 03/04 hasn't created it |
| `go/cmd/sobs/urlmap_native.go` | `endpointPaths["view_trace_explore"] = "/traces/explore"` |
| `go/cmd/sobs/server.go` | one `s.route` line |
| `templates/traces_explore.html` (new) | `{% extends "base.html" %}`, `_page_header_macros.html`, two-column layout (facets / main), datalist, `<details>` cheat sheet, ECharts as in `metrics_anomaly.html:356-385` |

Template rules from spec 03 §6 apply: only Jinja-subset constructs already in `traces.html` or
`metrics_anomaly.html`, numbers formatted in Go, `.table-responsive`, no new JS files or deps.
Query compile errors and chDB errors render the page with `error_msg` and HTTP 200, never 500.
A compile error runs no query, and the query text stays in the input so the user can fix it.

## 7. Tests

1. **Compiler unit tests** (`kvquery_test.go`, table-driven): one case per §2.2 row (exact SQL
   and args), precedence (`a b OR c`, `-(a OR b)`), case-insensitive reserved keys, lower-case
   `or` as a word, `:` inside values, quoted escapes, LIKE escaping of `%`/`_`/`\`, IN lists with
   and without wildcards, every limit, every error message with its position, alias pairs, env
   expression args, duration units including `µs`, bare-number duration error, duration
   overflow, `NaN`/`1e3` rejected as numbers, quoted `"*"` and `"a*"` as literals, an invalid
   key before `:` parsed as free text, the `https://x` trap, `ifNull` wrapping on comparisons
   and ranges, `kvGroupExpr` rejecting `duration` and the id keys. `kvAppend`: blank `q`,
   `q` with a top-level `OR` (the result must narrow), and a result over the limit → `ok=false`.
2. **Fuzz targets** (stdlib `testing.F`; their seed corpus runs on every plain `go test`, so CI
   covers them without `-fuzz`):
   - `FuzzCompileKV`: never panics. On success, contract §2.4 rules 1–3 hold.
   - `FuzzKVTermRoundTrip`: for any valid-UTF-8 `v` whose term fits the 2048-byte limit (skip
     longer inputs with `t.Skip`), `compileKV(kvTerm("service", v, false))` returns exactly
     `(ServiceName = ?)` with args `[v]`. The same holds for an attribute key and for
     `negate`.
   Seed both with the table-test inputs plus nasty strings (`'`, `\`, `?`, `)`, `OR`, `-x`, `*`,
   emoji, 3 KB of `(`).
3. **Handler tests** with `storetest.FakeDB`, rendering the real template through
   `go/internal/render`: spans list with `cols`, traces list (with and without root),
   facets present, timeseries grouped and ungrouped, top list, `toplist` without `group`,
   compile error → `error_msg` and **no** DB call, chDB error → `error_msg`, unknown enum params
   fall back to defaults, POST → 405. Assert args order and that no user value appears in SQL
   text.
4. **chdb execution test** (`//go:build chdb`, `trace_explore_chdb_test.go`). Open a temp store
   like `go/internal/store/insert_roundtrip_test.go`, apply `schemaSQL` via
   `splitSQLStatements`, insert ~12 spans across 3 traces (one trace whose root sits 30 min
   before `from`, one with no root at all, attributes using both old and new HTTP semconv keys,
   values containing `%`, `_`, `'`, `?`, numbers stored as strings), then:
   - for ~25 queries (one per §2.2 row and the nasty values), run `SELECT SpanId FROM otel_traces
     WHERE <W> AND <Q>` and assert the **exact span id set**. That is the semantic test the
     unit tests can't be. Include `-@http.status_code:>=500` (keyless spans must be in the set),
     LIKE with literal `_`/`%`, and a `kvAppend` result over a top-level `OR` query (the set
     must shrink);
   - run every §4 and §5 builder and assert shapes and key numbers (trace duration from the
     padded root, `(no root)` case, facet top-5 order and `LIMIT 5 BY`, `(none)` group,
     zero-fill vs gaps).
   **Add a `Dockerfile.ci` line** running it with `-tags chdb`. CI otherwise runs chdb tests only
   for `./goldenreplay/...` (`Dockerfile.ci:85-86`).

Coverage floor 85.0 % (`go/COVERAGE_FLOOR`): tests 1–3 must cover the new files without the chdb
test.

## 8. Performance

- `otel_traces` has **no skip indexes** (`schema.sql:24-54`) and is sorted by `(ServiceName,
  SpanName, toDateTime(Timestamp))`. Attribute, duration and status filters scan every span in
  the window's daily partitions. Reading `SpanAttributes` (a Map, i.e. two arrays) is the main
  cost, and facets always read it.
- Single embedded chDB with serialized access (02 §0): a slow explorer query delays ingest.
  Mitigations in this spec: default window **1h**, 7-day cap, no total count, facets in one scan,
  key catalog from the small `sobs_log_attr_keys` table.
- **Memory, not just time.** Two queries build big hash tables: trace step 1 groups by every
  `TraceId` in the window (with an empty `q` over 7 days, that's every trace), and facets group
  by `(fi, fv)`, which for a user facet like `@http.url` can mean one group per span. Append
  `SETTINGS max_execution_time = 20, max_memory_usage = 268435456` (named Go constants spliced
  as integers, not user input) to the list, facet and viz queries. Map both "timeout" and
  "memory limit exceeded" errors to "query too heavy, narrow the time window or add
  service:…". Whether chdb enforces these settings in-process is **unverified**. The chdb test
  runs one query with them to prove they parse; enforcement itself isn't tested (too slow, too
  flaky).
- A `service:` term is the cheapest filter because it hits the sort-key prefix. The cheat sheet
  says so.
- ponytail: no caching and no sampling. Add a per-URL 30 s cache or `SAMPLE` only if a
  request-log line shows a slow explorer page.

## 9. Golden-corpus plan (PR 4, batched)

In spec 03 §9's single re-capture PR: a link from the `/traces` filter form to
`/traces/explore` (passing `service`, `from_ts`, `to_ts`, but not `q`, whose regex syntax
differs), a paragraph and examples in `traces_help.html`, and an `aiActionPageTemplates` entry.
`/traces`'s own regex `q` stays as it is (captured). Retiring or merging it is a separate
decision.

## 10. Deferred

| Item | Why deferred / what it needs |
|---|---|
| Value autocomplete per key | A query per keystroke. Facet values already serve the common case |
| Saved searches in the existing saved-reports UI | `/api/reports*` is captured. The URL is the state, so bookmarks work today |
| `?` single-char wildcard, regex values, `@k:>=now-1h`-style relative times | Not required |
| More than one group-by key, `parent()`/root group-by | `[optional]` |
| Live mode on the explorer | `/tail` exists |
| Facet "N distinct" counts and numeric facet sliders (duration histogram facet) | Extra `uniq` scan. The service endpoint page (spec 03 §2.3) already has a latency histogram |
| Export a viz to a dashboard | Same path as spec 04 §5.4 (`add_chart`, literal SQL). The compiler's `?` args would need literal inlining with `unhex` for `queryDenyRe`; do it in a follow-up once spec 04's helper exists |
| `kind:` before T18 | Works after spec 02 PR A with no change here |

## 11. Acceptance criteria

**PR 1:** `compileKV`, `kvGroupExpr`, `kvTerm`, `kvAppend` and `traceKVProfile` exist with §7.1/§7.2 tests
green. The chdb semantic test passes and has a `Dockerfile.ci` line. No handler changes. Replay
green without re-capture.

**PR 2:** `/traces/explore` renders the span list and the trace list for `q`, `scope`, `cols`,
`sort` and pagination, with a facet panel whose +/− links round-trip through `kvTerm`, and key
autocomplete. Compile errors show a position. The Traces nav item is highlighted on full load and
after boosted navigation. `git diff --stat main -- templates/` lists only
`traces_explore.html`. Replay green without re-capture. Coverage ≥ 85 %. Screenshots (light,
dark, narrow).

**PR 3:** `viz=timeseries` (grouped and ungrouped, zero-fill only for `count`) and
`viz=toplist` (bar + table with drill-down links), with click-drag zoom and drill-down working
in a browser. Same replay, template and coverage checks as PR 2.

**Manual check (PR 2/3):** send spans with `http.route` and `http.response.status_code` through
`/v1/traces`. Then `@http.status_code:>=500` finds them (alias), `-@http.route:*` hides them,
grouping by `@http.route` shows one series per route, and a facet click narrows the list.
