package main

// The /traces/explore page (spec 05 §3, §4): URL params, one builder per query returning
// (sql, args) with args in text order, and the row -> view-model mapping. View models are []any
// of map[string]any because the template engine cannot read typed slices or struct fields.

import (
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	exploreMaxLimit = 500 // also bounds the trace stats IN list
	exploreMaxKeys  = 5   // per cols= and facets=
	// exploreTracePad widens the trace stats window so a trace that starts just before `from`
	// shows its real root and duration. ponytail: longer traces are truncated.
	exploreTracePad       = time.Hour
	exploreMaxExecutionS  = 20
	exploreMaxMemoryBytes = 268435456
)

// exploreSettings caps every list and facet query; whether chdb enforces it is unverified.
var exploreSettings = fmt.Sprintf(" SETTINGS max_execution_time = %d, max_memory_usage = %d",
	exploreMaxExecutionS, exploreMaxMemoryBytes)

// --- Params -------------------------------------------------------------------------

type exploreParams struct {
	q, scope, list, sort string
	cols, facets         []string // attribute keys without @
	limit, offset        int
}

// exploreEnum returns v when allowed, else def, so a raw param never travels further.
func exploreEnum(v, def string, allowed ...string) string {
	if slices.Contains(allowed, v) {
		return v
	}
	return def
}

// exploreKeys parses a comma list of attribute keys, dropping anything outside the grammar.
func exploreKeys(raw string) []string {
	var keys []string
	for _, k := range strings.Split(raw, ",") {
		k = strings.TrimPrefix(strings.TrimSpace(k), "@")
		attr := "@" + k
		if kvKeyLen(attr) != len(attr) || slices.Contains(keys, k) {
			continue
		}
		if keys = append(keys, k); len(keys) == exploreMaxKeys {
			break
		}
	}
	return keys
}

func parseExploreParams(r *http.Request) exploreParams {
	v := r.URL.Query()
	return exploreParams{
		q:      strings.TrimSpace(v.Get("q")),
		scope:  exploreEnum(v.Get("scope"), "all", "all", "entry"),
		list:   exploreEnum(v.Get("list"), "spans", "spans", "traces"),
		sort:   exploreEnum(v.Get("sort"), "ts", "ts", "duration"),
		cols:   exploreKeys(v.Get("cols")),
		facets: exploreKeys(v.Get("facets")),
		limit:  min(parseLimit(r, 50), exploreMaxLimit),
		offset: parseOffset(r),
	}
}

// --- Queries ------------------------------------------------------------------------

// exploreFilter is the scope and compiled q shared by the list and facet queries.
type exploreFilter struct {
	entry bool
	sql   string
	args  []any
}

// compileExploreFilter compiles q; on error the caller must run no query.
func compileExploreFilter(scope, q string) (exploreFilter, error) {
	sql, args, err := compileKV(q, traceKVProfile)
	return exploreFilter{entry: scope == "entry", sql: sql, args: args}, err
}

func exploreWindow(from, to time.Time) ([]string, []any) {
	return timeWindowConditions("Timestamp", normalizeChTimestampTime(from), normalizeChTimestampTime(to))
}

// where returns "<window> [AND <entry>] [AND <q>]" and its args.
func (f exploreFilter) where(from, to time.Time) (string, []any) {
	conds, args := exploreWindow(from, to)
	if f.entry {
		conds = append(conds, entrySpanPredicate)
	}
	if f.sql != "" {
		conds = append(conds, f.sql)
		args = append(args, f.args...)
	}
	return strings.Join(conds, " AND "), args
}

// exploreSpanListSQL fetches limit+1 rows (spec 05 §4.1); the sid tiebreak keeps paging stable.
func exploreSpanListSQL(p exploreParams, f exploreFilter, from, to time.Time) (string, []any) {
	sql := "SELECT Timestamp AS ts, TraceId AS tid, SpanId AS sid, SpanName AS name, ServiceName AS svc, " +
		"SpanKind AS kind, Duration AS dur_ns, StatusCode AS status, StatusMessage AS status_msg"
	var args []any
	for i, key := range p.cols {
		field, _, _ := kvResolve("@"+key, traceKVProfile)
		sql += fmt.Sprintf(", %s AS c%d", field.Expr, i+1)
		args = append(args, field.FieldArgs...)
	}
	where, whereArgs := f.where(from, to)
	order := "ts DESC, sid"
	if p.sort == "duration" {
		order = "dur_ns DESC, sid"
	}
	sql += " FROM otel_traces WHERE " + where + " ORDER BY " + order + " LIMIT ? OFFSET ?" + exploreSettings
	return sql, append(append(args, whereArgs...), p.limit+1, p.offset)
}

// exploreTraceMatchSQL is trace list step 1: the page of matching trace ids (spec 05 §4.2).
func exploreTraceMatchSQL(p exploreParams, f exploreFilter, from, to time.Time) (string, []any) {
	where, args := f.where(from, to)
	order := "first_ts DESC, tid"
	if p.sort == "duration" {
		order = "max_ns DESC, tid"
	}
	sql := "SELECT TraceId AS tid, min(Timestamp) AS first_ts, max(Duration) AS max_ns, count() AS matched " +
		"FROM otel_traces WHERE " + where + " GROUP BY TraceId ORDER BY " + order +
		" LIMIT ? OFFSET ?" + exploreSettings
	return sql, append(args, p.limit+1, p.offset)
}

// exploreTraceStatsSQL is step 2: whole-trace stats for ids, which must not be empty.
func exploreTraceStatsSQL(ids []string, from, to time.Time) (string, []any) {
	conds, windowArgs := exploreWindow(from.Add(-exploreTracePad), to.Add(exploreTracePad))
	sql := "SELECT TraceId AS tid, min(Timestamp) AS start_ts, " +
		"max(toUnixTimestamp64Nano(Timestamp) + toInt64(Duration)) - min(toUnixTimestamp64Nano(Timestamp)) AS trace_ns, " +
		"count() AS span_count, countIf(StatusCode = 'STATUS_CODE_ERROR') AS err_count, " +
		"uniqExact(ServiceName) AS svc_count, countIf(ParentSpanId = '') AS root_count, " +
		"argMinIf(ServiceName, Timestamp, ParentSpanId = '') AS root_svc, " +
		"argMinIf(SpanName, Timestamp, ParentSpanId = '') AS root_name, " +
		"argMin(ServiceName, Timestamp) AS first_svc, argMin(SpanName, Timestamp) AS first_name " +
		"FROM otel_traces WHERE TraceId IN (" + placeholders(len(ids)) + ") AND " +
		strings.Join(conds, " AND ") + " GROUP BY TraceId" + exploreSettings
	return sql, append(appendStrs(nil, ids), windowArgs...)
}

var exploreFixedFacets = []string{"service", "status", "kind", "resource", "env", "version",
	"@http.status_code", "@http.method"}

// exploreFacetKeys is the facet index -> key map: facet i (1-based) is keys[i-1]. User keys are
// always attributes, so facets=service never counts one thing and filters another.
func exploreFacetKeys(user []string) []string {
	keys := slices.Clone(exploreFixedFacets)
	for _, k := range user {
		if k = "@" + k; !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	return keys
}

// exploreFacetSQL counts the top 5 values of every facet in one scan (spec 05 §4.3). The
// expressions come from kvResolve, the same ones the facet links compile to.
func exploreFacetSQL(keys []string, f exploreFilter, from, to time.Time) (string, []any) {
	pairs := make([]string, len(keys))
	var args []any
	for i, key := range keys {
		field, _, _ := kvResolve(key, traceKVProfile)
		// toString gives every tuple the same (UInt8, String) type.
		pairs[i] = fmt.Sprintf("(toUInt8(%d), toString(%s))", i+1, field.Expr)
		args = append(args, field.FieldArgs...)
	}
	where, whereArgs := f.where(from, to)
	sql := "SELECT fi, fv, count() AS n FROM (SELECT arrayJoin([" + strings.Join(pairs, ", ") +
		"]) AS pair, pair.1 AS fi, pair.2 AS fv FROM otel_traces WHERE " + where +
		") WHERE fv != '' GROUP BY fi, fv ORDER BY fi, n DESC, fv LIMIT 5 BY fi" + exploreSettings
	return sql, append(args, whereArgs...)
}

// exploreKeyCatalogSQL reads the attribute keys OTLP ingest records (spec 05 §3.4).
func exploreKeyCatalogSQL() (string, []any) {
	return "SELECT DISTINCT AttrKey FROM sobs_log_attr_keys FINAL " +
		"WHERE RecordType IN ('span', 'resource') AND IsDeleted = 0 ORDER BY AttrKey LIMIT 2000", nil
}

var exploreMemoryRe = regexp.MustCompile(`(?i)memory_limit_exceeded|memory limit.*exceeded`)

// exploreQueryError turns a chdb error into the page's error_msg.
func exploreQueryError(err error) string {
	raw := err.Error()
	if strings.Contains(raw, "TIMEOUT_EXCEEDED") || strings.Contains(raw, "Timeout exceeded") ||
		exploreMemoryRe.MatchString(raw) {
		return "query too heavy, narrow the time window or add service:…"
	}
	return publicDashboardQueryError(err)
}

// --- View models --------------------------------------------------------------------

// explorePage drops the limit+1 probe row and reports whether it was there.
func explorePage(rows []map[string]any, limit int) ([]map[string]any, bool) {
	if len(rows) > limit {
		return rows[:limit], true
	}
	return rows, false
}

// exploreKeyOptions fills the kv-keys datalist: reserved keys, then @ catalog keys.
func exploreKeyOptions(catalog []map[string]any) []any {
	out := strsToAny(slices.Sorted(maps.Keys(traceKVProfile.Reserved)))
	for _, m := range catalog {
		if k := "@" + cStr(m, "AttrKey"); kvKeyLen(k) == len(k) {
			out = append(out, k)
		}
	}
	return out
}

// exploreTS trims a DateTime64(9) string to milliseconds.
func exploreTS(s string) string { return s[:min(len(s), 23)] }

// exploreMS formats a nanosecond column as milliseconds.
func exploreMS(m map[string]any, key string) string {
	return strconv.FormatFloat(cFloat(m, key)/1e6, 'f', 2, 64)
}

func exploreSpanRows(rows []map[string]any, cols []string) []any {
	out := make([]any, 0, len(rows))
	for _, m := range rows {
		values := make([]any, len(cols))
		for i := range cols {
			values[i] = cStr(m, "c"+strconv.Itoa(i+1))
		}
		out = append(out, map[string]any{
			"ts": exploreTS(cStr(m, "ts")), "trace_id": cStr(m, "tid"), "name": cStr(m, "name"),
			"service": cStr(m, "svc"), "kind": cStr(m, "kind"), "duration_ms": exploreMS(m, "dur_ns"),
			"status":     strings.ToLower(strings.TrimPrefix(cStr(m, "status"), "STATUS_CODE_")),
			"status_msg": cStr(m, "status_msg"), "cols": values,
		})
	}
	return out
}

// exploreTraceRows joins step 2 stats onto the step 1 rows, keeping the step 1 order.
func exploreTraceRows(match, stats []map[string]any) []any {
	byID := make(map[string]map[string]any, len(stats))
	for _, s := range stats {
		byID[cStr(s, "tid")] = s
	}
	out := make([]any, 0, len(match))
	for _, m := range match {
		id := cStr(m, "tid")
		row := map[string]any{
			"ts": exploreTS(cStr(m, "first_ts")), "trace_id": id, "matched": cStr(m, "matched"),
			"root_service": "—", "root_name": "—", "no_root": true,
			"duration_ms": "—", "spans": "—", "errors": 0, "services": "—",
		}
		if s, ok := byID[id]; ok {
			prefix := "first_"
			if cInt(s, "root_count") > 0 {
				prefix, row["no_root"] = "root_", false
			}
			row["ts"] = exploreTS(cStr(s, "start_ts"))
			row["root_service"], row["root_name"] = cStr(s, prefix+"svc"), cStr(s, prefix+"name")
			row["duration_ms"] = exploreMS(s, "trace_ns")
			row["spans"], row["services"] = cStr(s, "span_count"), cStr(s, "svc_count")
			row["errors"] = cInt(s, "err_count")
		}
		out = append(out, row)
	}
	return out
}

// exploreFacetValue returns the label of a stored facet value and the value its links filter
// on. ok is false for a stored value outside the enum map, which no term can express.
func exploreFacetValue(key, stored string) (string, bool) {
	field, _, _ := kvResolve(key, traceKVProfile)
	if field.Kind != kvKindEnum {
		return stored, true
	}
	for input, v := range field.Enum {
		if v == stored {
			return input, true
		}
	}
	return stored, false
}

// exploreFacetView builds one block per facet key. Each value links to the current URL (base)
// with the term appended to q; a URL is "" when the value can only show its count.
func exploreFacetView(keys []string, rows []map[string]any, q string, base url.Values) []any {
	values := make([][]any, len(keys))
	for _, m := range rows {
		i := cInt(m, "fi") - 1
		if i < 0 || i >= len(keys) {
			continue
		}
		label, linkable := exploreFacetValue(keys[i], cStr(m, "fv"))
		link := func(negate bool) string {
			next, ok := kvAppend(q, kvTerm(keys[i], label, negate), traceKVProfile)
			if !linkable || !ok {
				return ""
			}
			v := maps.Clone(base)
			v.Set("q", next)
			v.Del("offset")
			return "?" + v.Encode()
		}
		values[i] = append(values[i], map[string]any{
			"value": label, "count": cInt(m, "n"), "include_url": link(false), "exclude_url": link(true),
		})
	}
	out := make([]any, len(keys))
	for i, key := range keys {
		// "rows", not "values" or "items": those are dict methods in Jinja.
		out[i] = map[string]any{"key": key, "rows": append([]any{}, values[i]...)}
	}
	return out
}
