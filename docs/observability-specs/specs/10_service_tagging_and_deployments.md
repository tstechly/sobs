# Spec 10 — Service tagging (env scoping) and deployment tracking

Gaps: **T14** (env scoping across pages) and the rest of **T13** (deployment tracking: per-version
timeseries, new error types per version, version comparison). Spec 03 already ships the basic
versions table. Priority P1. Requirements: [01 §A7, §A8](../01_REQUIREMENTS.md).

| PR | What | Depends on | Golden re-capture | DDL |
|---|---|---|---|---|
| **PR 1** | `svctag_sql.go`: one env and one version expression per signal, `svcTagScope` (URL param → SQL), env value list; `/v1/errors` top-level `version`/`environment` | — (spec 05 PR 1 reuses it if it lands later) | **None** (§7) | None |
| **PR 2** | `env`/`version` scope + selector on the **new** pages (specs 03, 04, 05, 06, 07) | PR 1 and each target page | None | None |
| **PR 3** | Deployment tracking on spec 03's service page: version history (lookback), new error types and new endpoints vs. the previous version, requests and error % by version, deploy markers | PR 1, spec 03 PR 1; spec 02 PR A for meaningful OTLP error types (§4) | None | None |
| **PR 4** | `/traces/services/compare?service=&a=&b=`: two-version comparison (summary, error types, endpoints) | PR 3 | None | None |
| PR 5 | `env`/`version` on captured `/traces`, `/logs`, `/errors` (handler + selector + hidden form inputs + pagination links, all together) | PR 1 | **Yes**, joins spec 03 §9's batch | None |

If time runs short, cut in this order: registry deploy markers (§5.5), PR 4, the by-version
charts (§5.4). The version history table with new error types (§5.1–5.3) is the core of T13. The
scope on new pages (PR 2) is the core of T14.

---

## 1. Requirements coverage

| Requirement (A7/A8) | SOBS after this spec | Where |
|---|---|---|
| Reserved `env`/`service`/`version` tags across traces, logs, metrics | ✅ read from `deployment.environment.name` (then the deprecated `deployment.environment`) and `service.version`. Metrics only after spec 02 PR B (§3.3) | PR 1 |
| `env` dropdown scoping APM pages; `env:*` = all; untagged data = `env:none` | ✅ per page `env` URL param, no param = all, `none` = untagged | PR 2, PR 5 |
| Second primary tag (host/container tag, ≤ 100 values) | ❌ deferred (§9); spec 05 `key:value` covers ad-hoc filtering | — |
| Versions table: first/last seen, time active, req/s, error %, latency, error types, new endpoints; shown only when > 1 version | ✅ (§5.1–5.3). Shown when the lookback has ≥ 2 tagged versions, not only the window (§5.2) | PR 3 |
| New error types = types not seen in the immediately previous version, with the "not necessarily introduced by" caveat | ✅ SOBS definition of "previous" and "error type" (§4) | PR 3 |
| Requests/errors/error % by version graphs | ✅ req/s stacked + error % lines, top 5 versions | PR 3 |
| Latency by version graph | ❌ not required; deferred | — |
| Deployment markers on graphs | ✅ **SOBS extension** (beyond the requirements): version first seen, plus optional release-registry markers | PR 3 |
| Version comparison: any two versions in 30 days, error types new/gone/both, endpoint requests/latency/errors with % change | ✅ minus the comparison graphs (deferred) | PR 4 |
| Filter traces by version | ✅ spec 05 `version:` term; `version` param on new pages (PR 2) and on `/traces` (PR 5) | — |
| Automatic faulty deployment detection | ❌ deferred; spec 01 monitors on `version:` queries are the manual path | — |
| Version fallback from image tag / git SHA | ⛔ needs an agent; SOBS has no container metadata | — |

## 2. Where the tags live today

| Signal | Table / column | env / version present? | Evidence |
|---|---|---|---|
| OTLP spans | `otel_traces.ResourceAttributes` | yes, as sent | `otlpStringifyAttrs(resAttrs)`, `otlp_ingest.go:350` |
| OTLP logs | `otel_logs.LogAttributes` (resource attrs merged in) and `ResourceAttributes` | yes | state doc §3, spec 06 §2 |
| Synthetic span-error logs | `otel_logs.LogAttributes` = `otlpStringifyAttrs(merged)`; `ResourceAttributes = {}` | yes (merged) | `otlp_ingest.go:380-404` |
| `/v1/errors` | `LogAttributes` = the payload's `attributes` only | only if the client puts them in `attributes` | `handleV1Errors`, `handlers_v1_ingest.go:254-280` |
| RUM errors (`hyperdx_sessions`) | `LogAttributes` | no | `handleV1Rum` |
| OTLP metrics | `Attributes` = data-point attrs only | **no**, until spec 02 PR B merges resource attrs | spec 02 §B1 |
| SOBS self-telemetry | resource `deployment.environment` (old key) | yes | `telemetry.go:188` |

So the read side is: traces → `ResourceAttributes`, logs and errors → `LogAttributes` (spec 06 §2
made the same choice), metrics → `Attributes`.

## 3. PR 1 — `go/cmd/sobs/svctag_sql.go`

### 3.1 Expressions

```go
// svcTagEnvExpr is the env of a row: the semconv ≥1.27 key wins, then the deprecated one.
// mapCol is a fixed Go constant (ResourceAttributes, LogAttributes, Attributes), never input.
func svcTagEnvExpr(mapCol string) (string, []any) {
	return "if(mapContains(" + mapCol + ", ?), " + mapCol + "[?], " + mapCol + "[?])",
		[]any{"deployment.environment.name", "deployment.environment.name", "deployment.environment"}
}

func svcTagVersionExpr(mapCol string) (string, []any) {
	return mapCol + "[?]", []any{"service.version"}
}
```

This is exactly spec 05's `<fieldEnv>` (§2.2) and spec 06's log-side variant (§2.2). Whichever PR lands
first creates `svctag_sql.go`; `kvquery.go` must call these two functions instead of holding its own
copy. One expression per tag means the selector, the `env:` term, and the versions table can
never disagree.

### 3.2 Scope

```go
// svcTagScope is the env/version filter of one page request.
// env:  absent, "" or "*" → all; "none" → untagged (expr = ''); else exact match.
// version: absent or "" → all; "none" → untagged; else exact match.
type svcTagScope struct {
	Env, Version       string // as displayed ("none" for untagged)
	EnvSet, VersionSet bool
}

func parseSvcTagScope(r *http.Request) (svcTagScope, string /*errMsg*/)

// conds returns WHERE fragments + args for one signal's map column. Empty scope → nil, nil.
func (sc svcTagScope) conds(mapCol string) ([]string, []any)

// keep copies env/version into v, so every link a new page builds keeps the scope.
func (sc svcTagScope) keep(v url.Values)
```

- Values are trimmed. Longer than 200 bytes → `errMsg`, scope ignored, page still renders.
- `none` vs. a real env named `none`: they are the same. Document it in the help.
- Values are case-sensitive (exact SQL match). ponytail: no lower-casing; add when someone has
  `Prod` and `prod`.
- **No global handling.** Don't read `env` in `baseContext` or `base.html`: the captured
  `/api/setup-wizard/steps` cases already send `env=prod|dev|staging` with another meaning
  (`go/testdata/manifest.json`, `get__api_setup_wizard_*`), and a nav-level selector re-captures
  every HTML route.

### 3.3 Env value list

```go
// svcTagEnvValues lists env values with row counts for one signal, newest window first.
func (s *server) svcTagEnvValues(sig svcTagSignal, from, to time.Time) ([]svcTagValue, bool /*truncated*/, error)
```

| Signal | SQL (`<env>` from §3.1) | Scan bound |
|---|---|---|
| traces | `SELECT <env> AS env_value, count() AS n FROM otel_traces WHERE <W> AND ParentSpanId = '' GROUP BY env_value ORDER BY n DESC, env_value LIMIT 101` | window clipped to its last 24 h |
| logs | same over `otel_logs`, `LogAttributes`, no root filter | last 1 h of the window |
| metrics | same over `otel_metrics_gauge` `Attributes` | last 1 h, raw table only |

Unlike `ServiceName`, the map lookup is not in any sort key, so every call is a scan of the
clipped window. ponytail: no cache; add a 60 s `sync.Map` cache if the page shows up in
`/debug` timings. 101 rows → show 100 and "more…" (requirement A7 caps a *second* primary tag at 100
values; SOBS reuses the number for `env`). `''`
displays as `none`. The selected value is always in the list, even when the scan didn't see it.

### 3.4 `/v1/errors` top-level fields

Clients that can't set OTel resource attributes (browser error reporters, curl) may send
`"version"` and `"environment"` at the top level. After `attrs := rumStringifyAttrs(attrsIn)`:

- `version` non-empty and `attrs["service.version"]` absent → set it.
- `environment` non-empty and neither `deployment.environment.name` nor `deployment.environment`
  in `attrs` → set `deployment.environment.name`.

Set nothing for empty or absent values: `rememberLogAttrKeys` records every key, so a key set to
`""` would change the captured attribute-key responses after `post__v1_errors` (body `{}`).
`attributes` keeps winning over top-level fields.

## 4. Definitions (SOBS choices, labelled as such in the UI help)

- **Lookback.** `L = to − 30 d` (the comparison range, requirement A7). Version history, error types and
  the compare page read `[L, to)` and **not** the display window. Spec 03's window-clipped
  first/last seen makes a previous version that left the window look absent, so every error type
  would look new. Rows older than the TTL are simply missing.
- **Tagged version.** `svcTagVersionExpr(...) != ''`. Untagged rows never join the ordering. They
  feed only the "untagged %" hint.
- **Version order.** By `first_seen` (min `Timestamp` of entry spans in the lookback, same env
  scope), ties by version string ascending. Not semver: version strings are free-form.
- **Previous version** of V = the tagged version just before V in that order. The oldest
  version, and the oldest version kept by `LIMIT 50`, have no previous version and show `—`.
  A rollback (v1 → v2 → v1) doesn't reorder: v1 keeps its first `first_seen`.
- **Error type** = the `/errors` grouped-mode type key, `GroupType`
  (`handlers_pages.go:3045`): `substring(replaceRegexpAll(lower(if(exception.type != '',
  exception.type, 'Error')), '\s+', ' '), 1, 220)` over `errorSourcesSQL`. Same key as the
  `/errors` page, so case variants are one type. Requirement A7 counts error types, not messages, so the
  message isn't part of the key. **Depends on spec 02 PR A:** today the synthetic span-error
  rows get `exception.type` only from a span *attribute*, else `SpanError`
  (`otlp_ingest.go:383`). OTel SDKs record exceptions as span *events*, so before PR A most
  OTLP trace errors collapse into one `spanerror` type and "new error types" reads 0. The UI
  shows a hint when `spanerror` is more than half of a version's error rows.
- **Error-row version** = `svcTagVersionExpr("LogAttributes")`. Error rows without a version are
  ignored.
- **New error types(V)** = types(V) − types(prev(V)). **New endpoints(V)** = entry-span
  `SpanName`s of V − those of prev(V). UI caveat (requirement A7): "seen in this
  version and not in the previous one; not necessarily introduced by it".
- **Active** = `last_seen ≥ to − max(stepS, 300 s)`. **Time active** = `last_seen − first_seen`.

## 5. PR 3 — deployment tracking on the service page

Replaces spec 03 §4.4's versions query (the window-only one). Everything renders inside spec 03's
existing `templates/service.html` (service mode). No new route.

### 5.1 Query V1: version history

```sql
SELECT <ver> AS ver,
       min(Timestamp) AS first_seen, max(Timestamp) AS last_seen,
       count() AS life_requests, countIf(<ERR>) AS life_errors,
       quantile(0.95)(Duration) AS life_p95_ns,
       countIf(<W>) AS requests, countIf(<W> AND <ERR>) AS errors,
       quantileIf(0.95)(Duration, <W>) AS p95_ns,
       groupUniqArray(500)(SpanName) AS endpoints
  FROM otel_traces
 WHERE ServiceName = ? AND <E> AND Timestamp >= <L> AND Timestamp < <to> [AND <env scope>]
 GROUP BY ver
 ORDER BY first_seen DESC
 LIMIT 50
 SETTINGS max_execution_time = 10
```

`<ver>` and `<env scope>` come from §3; `<W>`, `<E>`, `<ERR>` are spec 03 §4. A `version`
param on the service page filters tiles, charts and endpoints, **not** V1/V2/V3: those need
every version. `ServiceName` leads the `otel_traces` sort key (`schema.sql:53`), so the 30-day
scan is pruned to one service. On a timeout or error, the section shows "version history
unavailable: <short error>" and the rest of the page renders. Never return 500.

### 5.2 Query V2: error types per version

```sql
SELECT <ver over LogAttributes> AS ver, <GroupType> AS gtype,
       any(LogAttributes[?]) AS type_display, count() AS n
  FROM (<errorSourcesSQL>)
 WHERE ServiceName = ? AND Timestamp >= <L> AND Timestamp < <to>
   AND <ver over LogAttributes> != '' [AND <env scope over LogAttributes>]
 GROUP BY ver, gtype
 ORDER BY n DESC
 LIMIT 5000
 SETTINGS max_execution_time = 10
```

Extract `GroupType`'s SQL text from `handleViewErrors` into a package const
`errorGroupTypeSQL`. The captured `/errors` SQL text must stay **byte-identical**, so assert the
grouped probe SQL string in a test before and after. The `any(...)` arg is `exception.type`.
5000 rows hit → mark new error counts "≈".

### 5.3 Versions table

Pure Go, `versionHistory(v1Rows, v2Rows, to, stepS) versionView`, unit-tested with the vectors
in §8:

- Show the table when the lookback has **≥ 2 tagged versions**. Requirement A7 needs it only when more than
  one version reports in the interval. The SOBS rule also keeps yesterday's deploy visible in a
  1 h window.
- Rows = versions with window traffic, plus the previous version of each, capped at 20. Active
  rows first, then `first_seen` desc.
- Columns: version, first seen, last seen, time active, req/s and error % and p95 (window; `—`
  without window traffic), **new error types** (count, `≈` if truncated, hover list of
  `type_display`, `—` without a previous version), **new endpoints** (count, `≥500` if
  `groupUniqArray` hit its cap), and Compare (PR 4: `a=prev&b=this&to_ts=<to>`).
- Error type links go to spec 06's explorer when it exists:
  `/logs/explore?q=service:"S" version:"V" @exception.type:"<type_display>"`. When the type
  has no `exception.type` (`gtype = 'error'`), use `service:"S" version:"V" status:error`.
  Quote values. The match is exact case, so a case variant of the type isn't listed.
- Hint under the table: "N % of requests in the window have no `service.version`", with a link
  to the onboarding text (`onboarding_issues.go:723`) when N > 0. This is the "service tagging
  coverage" signal.

### 5.4 Query V3: requests and errors by version

```sql
SELECT toUnixTimestamp(toStartOfInterval(Timestamp, INTERVAL ? SECOND)) AS bucket_s,
       if(<ver> IN (?, …), <ver>, if(<ver> = '', ?, ?)) AS ver,
       count() AS requests, countIf(<ERR>) AS errors
  FROM otel_traces
 WHERE ServiceName = ? AND <E> AND <W floored> [AND <env scope>]
 GROUP BY bucket_s, ver
 ORDER BY bucket_s, ver
```

The `IN` list holds the ≤ 5 tagged versions with the most window requests, taken from V1. The
last two args are `"(untagged)"` and `"(other)"`. Skip V3 when V1 failed or has no tagged version
with window traffic. Two charts under spec 03's charts: "Requests/s by version" (stacked area,
`requests/stepS`) and "Error % by version" (lines, gap at 0 requests). Same zero-fill
(`fillBuckets`) as spec 03.

### 5.5 Deploy markers (SOBS extension)

- **Telemetry markers** (always): a vertical ECharts `markLine` at each tagged version's
  `first_seen` that falls inside the floored series window, on every service-page chart, labelled
  with the version. Skip the oldest version in V1: its `first_seen` is usually where retention
  begins, not a deploy.
- **Registry markers** (optional, cut first): rows from `sobs_app_releases` whose app matches
  the service. No app → service resolver exists today. `cve_scan.go:434-440` treats the app name
  (else slug) as the service, and the onboarding text says `service.version` must equal the
  registered release version. So use the convention **`sobs_apps.Slug = ServiceName OR
  sobs_apps.Name = ServiceName`**:

  ```sql
  SELECT r.ReleaseVersion AS rel_version, r.Environment AS rel_env, r.ReleasedAt AS released_at
    FROM sobs_app_releases AS r FINAL
   WHERE r.IsDeleted = 0
     AND r.AppId IN (SELECT Id FROM sobs_apps FINAL WHERE IsDeleted = 0 AND (Slug = ? OR Name = ?))
     AND r.ReleasedAt >= parseDateTime64BestEffort(?, 3) AND r.ReleasedAt < parseDateTime64BestEffort(?, 3)
     [AND (r.Environment = ? OR r.Environment = '')]
   ORDER BY released_at
   LIMIT 50
  ```

  Dashed lines labelled `release <rel_version>`. The env condition applies only when an env scope
  is set. Check in the chdb test that `FINAL` with a table alias parses; otherwise drop the alias.

## 6. PR 4 — `/traces/services/compare`

`GET /traces/services/compare?service=S&a=VA&b=VB[&env=…][&to_ts=…]`. Endpoint `view_traces`
(nav highlight), registered as `view_service_compare` in `urlmap_native.go`. 405 for other
methods. `to_ts` anchors the lookback (`L = to − 30 d`, default `to` = now). The service page's
Compare link passes its own `to`, so "previous" means the same version on both pages.

- Defaults: `b` = newest tagged version by `first_seen`, `a` = previous(b). Unknown or equal
  versions → message plus version pickers (two `<select>`s from V1).
- **Summary** for A and B from V1's `life_*` columns: requests, req/s over time active
  (`max(last − first, 60 s)`), error %, p95, first/last seen.
- **Error types** from V2 (already per version): three lists, "only in B (new)", "only in A (no
  longer seen)", "in both" with counts per version, plus the §4 "not necessarily introduced by it" caveat.
- **Endpoints**, query V4:

  ```sql
  SELECT SpanName AS resource, <ver> AS ver,
         count() AS requests, countIf(<ERR>) AS errors, quantile(0.95)(Duration) AS p95_ns
    FROM otel_traces
   WHERE ServiceName = ? AND <E> AND Timestamp >= <L> AND Timestamp < <to>
     AND <ver> IN (?, ?) [AND <env scope>]
   GROUP BY resource, ver
   LIMIT 2000
   SETTINGS max_execution_time = 10
  ```

  Per endpoint, show A and B req/s (each over its own time active), error %, p95, and % change
  = `(B − A) / A`. If A = 0 the cell shows `new`; an endpoint missing in B is `gone`. Sort
  param `csort ∈ {error_change, p95_change, rate_change, name}`, default `error_change` desc,
  from a Go allowlist.
- Deferred: the comparison graphs (requests and errors over time per version).

## 7. Golden-corpus and nav analysis

- PR 1: no route. `/v1/errors` changes only when `version`/`environment` are non-empty. The one
  captured case (`post__v1_errors`) sends `{}`. Run the replay to prove it.
- PR 2–4: new pages are uncaptured (`go/testdata/manifest.json` has only `/traces` and
  `/traces/help` under `/traces`). The selector partial `templates/_svctag_scope.html` is a new file
  included only by new templates (`{% include %}` is supported, see `logs.html:920`). New
  links on captured pages wait for PR 5.
- Until PR 5, links from new pages to `/traces`, `/logs` and `/errors` carry `service` and the
  window but not the scope. Next to those links, show a muted "(all envs)" when a scope is set.
  Don't half-wire the captured handlers: accepting `env` there without hidden form inputs and
  pagination links would silently drop the filter on page 2.
- PR 5 (batch): the `/traces` (`handlers_pages.go:2857`), `/logs` (both the structured branch
  `:2443-2473` and the `sql` branch `:2430-2441`) and `/errors` (`:3008`) conditions gain
  `sc.conds(...)` **only when the scope is set**, so the default SQL text is unchanged. Their
  templates gain the selector, hidden inputs and scope-keeping pagination/sort links, and the
  service page links drop "(all envs)". This changes every `get__traces*`, `get__logs*` and
  `get__errors*` capture. Note: `/traces` with only a scope set no longer takes the
  `activePartRows` fast count path (`:2877`); that is expected.

## 8. Tests

- `svcTagScope`: absent / `""` / `*` → no conds; `none` → `<expr> = ''`; value → `<expr> = ?`;
  201-byte value → errMsg; `keep` round-trip. For every builder:
  `strings.Count(sql, "?") == len(args)`.
- **`versionHistory` vectors** (FakeDB rows, timestamps as strings):
  1. v1 types {a, b}, v2 types {a, c} → v2 new = {c}, v1 new = `—`.
  2. Rollback: v1 first_seen t1, v2 t2, v1 rows again at t3 → order v1, v2; prev(v2) = v1;
     v1 has no previous.
  3. Untagged rows: excluded from the order; untagged % = untagged window requests / all window
     requests.
  4. Previous outside the window: v1 has no window traffic, v2 has → the table shows v2 and v1;
     v2 new types are computed against v1.
  5. Tie on first_seen: `1.10` and `1.9` at the same ms → ordered by string (`1.10` first).
  6. Case: v1 has `TypeError`, v2 has `typeerror` → same gtype, 0 new.
  7. V1 returns 50 rows → the oldest kept row shows `—`.
  8. prev has no error rows → every V type is new. V with no error rows → 0 new.
  9. Only one tagged version in the lookback → table hidden, the "untagged %" hint still shows.
- FakeDB: the service page issues V1–V3 with the expected SQL and args. V1 error → section
  message, HTTP 200. The compare page picks default a/b. `errorGroupTypeSQL` extraction keeps
  `handleViewErrors`' grouped SQL byte-identical (assert the full string).
- **chdb test** (`-tags chdb`, own `Dockerfile.ci` line): seed spans for `svc` with v1 (incl.
  an error log with `exception.type=TypeError`), v2 (`typeerror` and `KeyError`), untagged rows,
  `deployment.environment=prod` on some and `deployment.environment.name=staging` on others.
  Assert: V1–V4 run (including the `SETTINGS` clauses and the registry `FINAL` alias), the env
  list returns `prod`, `staging`, `none`, scope `none` matches only untagged rows, and new types
  for v2 = {keyerror}. The spec's SQL is unexecuted until this test passes.

## 9. Deferred

| Item | Why / when |
|---|---|
| Second primary tag (`host`, `k8s.cluster.name`, …) | Spec 05 `key:value` covers ad-hoc filters. Add a `tag2` param reusing `svcTagScope` if asked |
| Persisted default env (cookie or setting) | Persistence is not required. Links carry the param. Add a `sobs_app_settings` key `apm.default_env` if users ask |
| Latency-by-version chart, comparison graphs | Not required. One more V3 column (`quantile`) when needed |
| Automatic faulty deployment detection | `[optional]`. A spec 01 monitor on `service:S version:V` error % is the manual path |
| Env scope on metrics rollups | `otel_metrics_1m_agg` keeps no attributes; env works on the raw tables (48 h) after spec 02 PR B only. Spec 04's explorer disables the selector with a note when the window needs the rollup |
| Lower-cased env/version values | Exact match today (§3.2) |
| RUM `version`/`env` fields | RUM events carry none today. Add when the browser SDK sends them |

## 10. Acceptance criteria

- A span tagged `deployment.environment.name=staging` and one tagged
  `deployment.environment=prod` show up under `env=staging` and `env=prod`, and `env=none` shows
  only untagged rows. The same scope gives the same rows on `/traces/services`,
  `/traces/explore`, `/traces/map` and (logs) `/logs/explore`.
- The service page for a service with ≥ 2 tagged versions shows the versions table with new error
  types and new endpoints vs. the previous version. The by-version charts and first-seen
  markers render. A V1 timeout leaves the page usable.
- The compare page defaults to the latest version vs. its previous one and lists new, gone and
  shared error types and the endpoint deltas.
- `go test ./goldenreplay/...` (chdb) is green **without** a re-capture for PRs 1–4.
  `git diff --stat main -- templates/` lists only new files. The chdb test passes. Coverage ≥
  85.0 %.
