package main

import (
	"errors"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func traceExploreParamsFor(query string) exploreParams {
	return parseExploreParams(httptest.NewRequest("GET", "/traces/explore?"+query, nil))
}

func TestTraceExploreParams(t *testing.T) {
	got := traceExploreParamsFor("")
	want := exploreParams{scope: "all", list: "spans", sort: "ts", limit: 50}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("defaults = %+v, want %+v", got, want)
	}

	got = traceExploreParamsFor("q=+service%3Aapi+&scope=entry&list=traces&sort=duration&limit=9999&offset=7")
	want = exploreParams{q: "service:api", scope: "entry", list: "traces", sort: "duration", limit: 500, offset: 7}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("explicit = %+v, want %+v", got, want)
	}

	got = traceExploreParamsFor("scope=x&list=y&sort=Duration%3BDROP&limit=abc&offset=-3")
	want = exploreParams{scope: "all", list: "spans", sort: "ts", limit: 50}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("unknown values = %+v, want %+v", got, want)
	}
}

// cols= and facets= keys: @ optional, KEYCHARS only, deduplicated, at most five.
func TestTraceExploreKeyLists(t *testing.T) {
	raw := url.QueryEscape(" @a , a,,b'c,@@d,e f,@, g ,h,i,j,k")
	p := traceExploreParamsFor("cols=" + raw + "&facets=x.y,%40z/1-2_3")
	if want := []string{"a", "g", "h", "i", "j"}; !slices.Equal(p.cols, want) {
		t.Errorf("cols = %q, want %q", p.cols, want)
	}
	if want := []string{"x.y", "z/1-2_3"}; !slices.Equal(p.facets, want) {
		t.Errorf("facets = %q, want %q", p.facets, want)
	}
}

var (
	traceExploreFrom = time.Date(2026, 3, 29, 12, 0, 0, 0, time.UTC)
	traceExploreTo   = traceExploreFrom.Add(time.Hour)
)

const traceExploreWindowSQL = "Timestamp >= parseDateTime64BestEffort(?, 9) AND Timestamp < parseDateTime64BestEffort(?, 9)"

var traceExploreWindowArgs = []any{"2026-03-29 12:00:00.000000", "2026-03-29 13:00:00.000000"}

func traceExploreCheckSQL(t *testing.T, sql string, args, wantArgs []any) {
	t.Helper()
	if n := strings.Count(sql, "?"); n != len(args) {
		t.Errorf("%d placeholders for %d args: %s", n, len(args), sql)
	}
	if !reflect.DeepEqual(args, wantArgs) {
		t.Errorf("args = %#v, want %#v", args, wantArgs)
	}
}

func traceExploreArgs(parts ...[]any) []any { return slices.Concat(parts...) }

const traceExploreSettingsSQL = " SETTINGS max_execution_time = 20, max_memory_usage = 268435456"

func TestTraceExploreSpanListSQL(t *testing.T) {
	p := exploreParams{scope: "all", sort: "ts", limit: 50, offset: 100}
	sql, args := exploreSpanListSQL(p, exploreFilter{}, traceExploreFrom, traceExploreTo)
	want := "SELECT Timestamp AS ts, TraceId AS tid, SpanId AS sid, SpanName AS name, ServiceName AS svc, " +
		"SpanKind AS kind, Duration AS dur_ns, StatusCode AS status, StatusMessage AS status_msg " +
		"FROM otel_traces WHERE " + traceExploreWindowSQL + " ORDER BY ts DESC, sid LIMIT ? OFFSET ?" +
		traceExploreSettingsSQL
	if sql != want {
		t.Errorf("sql = %s\nwant  %s", sql, want)
	}
	traceExploreCheckSQL(t, sql, args, traceExploreArgs(traceExploreWindowArgs, []any{51, 100}))

	// Columns, scope=entry and a query: args follow the text order.
	p = exploreParams{scope: "entry", sort: "duration", limit: 10, cols: []string{"http.method", "user.id"}}
	filter, err := compileExploreFilter(p.scope, "service:api")
	if err != nil {
		t.Fatal(err)
	}
	sql, args = exploreSpanListSQL(p, filter, traceExploreFrom, traceExploreTo)
	for _, part := range []string{
		", if(mapContains(SpanAttributes, ?), SpanAttributes[?], SpanAttributes[?]) AS c1, SpanAttributes[?] AS c2 FROM",
		" AND " + entrySpanPredicate + " AND (ServiceName = ?) ORDER BY dur_ns DESC, sid LIMIT",
	} {
		if !strings.Contains(sql, part) {
			t.Errorf("sql lacks %q: %s", part, sql)
		}
	}
	traceExploreCheckSQL(t, sql, args, traceExploreArgs(
		[]any{"http.method", "http.method", "http.request.method", "user.id"},
		traceExploreWindowArgs, []any{"api", 11, 0}))
}

func TestTraceExploreFilterError(t *testing.T) {
	if _, err := compileExploreFilter("all", "service:"); err == nil || !strings.Contains(err.Error(), "position") {
		t.Errorf("err = %v, want a positioned compile error", err)
	}
}

func TestTraceExploreTraceSQL(t *testing.T) {
	filter, _ := compileExploreFilter("all", "service:api")
	sql, args := exploreTraceMatchSQL(exploreParams{sort: "ts", limit: 20, offset: 40}, filter, traceExploreFrom, traceExploreTo)
	want := "SELECT TraceId AS tid, min(Timestamp) AS first_ts, max(Duration) AS max_ns, count() AS matched " +
		"FROM otel_traces WHERE " + traceExploreWindowSQL + " AND (ServiceName = ?) " +
		"GROUP BY TraceId ORDER BY first_ts DESC, tid LIMIT ? OFFSET ?" + traceExploreSettingsSQL
	if sql != want {
		t.Errorf("step 1 = %s\nwant     %s", sql, want)
	}
	traceExploreCheckSQL(t, sql, args, traceExploreArgs(traceExploreWindowArgs, []any{"api", 21, 40}))

	sql, _ = exploreTraceMatchSQL(exploreParams{sort: "duration", limit: 20}, filter, traceExploreFrom, traceExploreTo)
	if !strings.Contains(sql, "ORDER BY max_ns DESC, tid LIMIT") {
		t.Errorf("duration sort: %s", sql)
	}

	// Step 2 ignores q and scope and pads the window by one hour on both sides.
	sql, args = exploreTraceStatsSQL([]string{"t1", "t2"}, traceExploreFrom, traceExploreTo)
	for _, part := range []string{
		"countIf(ParentSpanId = '') AS root_count",
		"argMinIf(ServiceName, Timestamp, ParentSpanId = '') AS root_svc",
		"WHERE TraceId IN (?,?) AND " + traceExploreWindowSQL + " GROUP BY TraceId" + traceExploreSettingsSQL,
	} {
		if !strings.Contains(sql, part) {
			t.Errorf("step 2 lacks %q: %s", part, sql)
		}
	}
	traceExploreCheckSQL(t, sql, args, []any{"t1", "t2", "2026-03-29 11:00:00.000000", "2026-03-29 14:00:00.000000"})
}

func TestTraceExploreFacetKeys(t *testing.T) {
	got := exploreFacetKeys([]string{"user.id", "http.method", "service"})
	want := []string{"service", "status", "kind", "resource", "env", "version",
		"@http.status_code", "@http.method", "@user.id", "@service"}
	if !slices.Equal(got, want) {
		t.Errorf("keys = %q, want %q", got, want)
	}
}

func TestTraceExploreFacetSQL(t *testing.T) {
	filter, _ := compileExploreFilter("entry", "kind:server")
	sql, args := exploreFacetSQL(exploreFacetKeys([]string{"service"}), filter, traceExploreFrom, traceExploreTo)
	for _, part := range []string{
		"SELECT fi, fv, count() AS n FROM (SELECT arrayJoin([(toUInt8(1), toString(ServiceName)), (toUInt8(2), toString(StatusCode)), ",
		"(toUInt8(6), toString(ResourceAttributes[?]))",
		// facets=service is the attribute, never the reserved column its links would not filter.
		"(toUInt8(9), toString(SpanAttributes[?]))]) AS pair, pair.1 AS fi, pair.2 AS fv FROM otel_traces WHERE ",
		" AND " + entrySpanPredicate + " AND (SpanKind = ?)) WHERE fv != '' GROUP BY fi, fv ORDER BY fi, n DESC, fv LIMIT 5 BY fi" + traceExploreSettingsSQL,
	} {
		if !strings.Contains(sql, part) {
			t.Errorf("sql lacks %q: %s", part, sql)
		}
	}
	traceExploreCheckSQL(t, sql, args, traceExploreArgs(
		[]any{"deployment.environment.name", "deployment.environment.name", "deployment.environment",
			"service.version",
			"http.status_code", "http.status_code", "http.response.status_code",
			"http.method", "http.method", "http.request.method",
			"service"},
		traceExploreWindowArgs, []any{"SERVER"}))
}

func TestTraceExploreKeyCatalog(t *testing.T) {
	sql, args := exploreKeyCatalogSQL()
	if !strings.Contains(sql, "FROM sobs_log_attr_keys FINAL") || !strings.Contains(sql, "LIMIT 2000") || len(args) != 0 {
		t.Errorf("sql = %s, args = %v", sql, args)
	}
	got := exploreKeyOptions([]map[string]any{{"AttrKey": "user.id"}, {"AttrKey": "bad key"}})
	for _, want := range []any{"service", "duration", "@user.id"} {
		if !slices.Contains(got, want) {
			t.Errorf("options lack %v: %v", want, got)
		}
	}
	// A key the grammar cannot express is not suggested.
	if slices.Contains(got, any("@bad key")) {
		t.Errorf("options hold an unparsable key: %v", got)
	}
}

func TestTraceExplorePage(t *testing.T) {
	rows := []map[string]any{{}, {}, {}}
	if got, next := explorePage(rows, 2); len(got) != 2 || !next {
		t.Errorf("over limit: len %d next %v", len(got), next)
	}
	if got, next := explorePage(rows, 3); len(got) != 3 || next {
		t.Errorf("at limit: len %d next %v", len(got), next)
	}
}

func TestTraceExploreSpanRows(t *testing.T) {
	got := exploreSpanRows([]map[string]any{{
		"ts": "2026-03-29 12:00:01.000000000", "tid": "t1", "sid": "s1", "name": "GET /x", "svc": "api",
		"kind": "SERVER", "dur_ns": "1234567", "status": "STATUS_CODE_ERROR", "status_msg": "boom",
		"c1": "GET", "c2": "",
	}}, []string{"http.method", "user.id"})
	want := []any{map[string]any{
		"ts": "2026-03-29 12:00:01.000", "trace_id": "t1", "name": "GET /x", "service": "api",
		"kind": "SERVER", "duration_ms": "1.23", "status": "error", "status_msg": "boom",
		"cols": []any{"GET", ""},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("rows = %#v\nwant  %#v", got, want)
	}
}

func TestTraceExploreJoinTraces(t *testing.T) {
	match := []map[string]any{
		{"tid": "b", "first_ts": "2026-03-29 12:10:00.000000000", "matched": "2"},
		{"tid": "a", "first_ts": "2026-03-29 12:05:00.000000000", "matched": "1"},
		{"tid": "gone", "first_ts": "2026-03-29 12:01:00.000000000", "matched": "1"},
	}
	// Step 2 returns rows in any order; the step 1 order wins.
	stats := []map[string]any{
		{"tid": "a", "start_ts": "2026-03-29 11:30:00.000000000", "trace_ns": "2500000", "span_count": "3",
			"err_count": "1", "svc_count": "2", "root_count": "0",
			"root_svc": "", "root_name": "", "first_svc": "worker", "first_name": "job"},
		{"tid": "b", "start_ts": "2026-03-29 12:10:00.000000000", "trace_ns": "1000000", "span_count": "5",
			"err_count": "0", "svc_count": "1", "root_count": "1",
			"root_svc": "api", "root_name": "GET /", "first_svc": "db", "first_name": "select"},
	}
	got := exploreTraceRows(match, stats)
	want := []any{
		map[string]any{"ts": "2026-03-29 12:10:00.000", "trace_id": "b", "root_service": "api", "root_name": "GET /",
			"no_root": false, "duration_ms": "1.00", "spans": "5", "errors": 0, "services": "1", "matched": "2"},
		map[string]any{"ts": "2026-03-29 11:30:00.000", "trace_id": "a", "root_service": "worker", "root_name": "job",
			"no_root": true, "duration_ms": "2.50", "spans": "3", "errors": 1, "services": "2", "matched": "1"},
		// A trace that vanished between the two queries keeps its row.
		map[string]any{"ts": "2026-03-29 12:01:00.000", "trace_id": "gone", "root_service": "—", "root_name": "—",
			"no_root": true, "duration_ms": "—", "spans": "—", "errors": 0, "services": "—", "matched": "1"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("rows = %#v\nwant  %#v", got, want)
	}
}

// facetLinks returns the facet block for key as value -> {include q, exclude q}; "" = no link.
func traceExploreFacetLinks(t *testing.T, facets []any, key string) map[string][2]string {
	t.Helper()
	for _, f := range facets {
		m := f.(map[string]any)
		if m["key"] != key {
			continue
		}
		out := map[string][2]string{}
		for _, r := range m["rows"].([]any) {
			row := r.(map[string]any)
			var qs [2]string
			for i, name := range []string{"include_url", "exclude_url"} {
				link := row[name].(string)
				if link == "" {
					continue
				}
				u, err := url.Parse(link)
				if err != nil || !strings.HasPrefix(link, "?") {
					t.Fatalf("bad link %q: %v", link, err)
				}
				v := u.Query()
				if v.Get("scope") != "entry" || v.Has("offset") {
					t.Errorf("link must keep scope and drop offset: %q", link)
				}
				qs[i] = v.Get("q")
			}
			out[row["value"].(string)] = qs
		}
		return out
	}
	t.Fatalf("no facet %q", key)
	return nil
}

func TestTraceExploreFacetView(t *testing.T) {
	keys := exploreFacetKeys([]string{"user.id"})
	rows := []map[string]any{
		{"fi": float64(1), "fv": "my api", "n": "7"},
		{"fi": float64(2), "fv": "STATUS_CODE_ERROR", "n": "3"},
		{"fi": float64(3), "fv": "weird", "n": "2"},
		{"fi": float64(3), "fv": "SERVER", "n": "1"},
		{"fi": float64(9), "fv": "*", "n": "1"},
		{"fi": float64(99), "fv": "out of range", "n": "1"},
		{"fi": float64(0), "fv": "out of range", "n": "1"},
	}
	base := url.Values{"scope": {"entry"}, "offset": {"50"}, "q": {"a OR b"}}
	facets := exploreFacetView(keys, rows, "a OR b", base)
	if len(facets) != len(keys) {
		t.Fatalf("%d facets, want %d", len(facets), len(keys))
	}
	for key, want := range map[string]map[string][2]string{
		"service": {"my api": {`(a OR b) service:"my api"`, `(a OR b) -service:"my api"`}},
		// Enum values show and link by their input spelling.
		"status": {"error": {"(a OR b) status:error", "(a OR b) -status:error"}},
		// A stored value outside the enum map is count only.
		"kind":     {"weird": {"", ""}, "server": {"(a OR b) kind:server", "(a OR b) -kind:server"}},
		"@user.id": {"*": {`(a OR b) @user.id:"*"`, `(a OR b) -@user.id:"*"`}},
	} {
		if got := traceExploreFacetLinks(t, facets, key); !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if base.Get("q") != "a OR b" || base.Get("offset") != "50" {
		t.Errorf("base values were modified: %v", base)
	}
	if got := facets[0].(map[string]any)["rows"].([]any)[0].(map[string]any)["count"]; got != 7 {
		t.Errorf("count = %v, want 7", got)
	}

	// No links when q does not compile, or when appending would exceed a limit.
	for _, q := range []string{"service:", strings.Repeat("x", kvMaxBytes-2)} {
		got := traceExploreFacetLinks(t, exploreFacetView(keys, rows, q, base), "service")
		if want := map[string][2]string{"my api": {}}; !reflect.DeepEqual(got, want) {
			t.Errorf("q %.20q = %q, want no links", q, got)
		}
	}
}

func TestTraceExploreQueryError(t *testing.T) {
	const heavy = "query too heavy, narrow the time window or add service:…"
	for _, raw := range []string{
		"chdb query: Code: 159. DB::Exception: Timeout exceeded: elapsed 20.1 seconds. (TIMEOUT_EXCEEDED)",
		"Code: 241. DB::Exception: Memory limit (for query) exceeded: would use 256.01 MiB. (MEMORY_LIMIT_EXCEEDED)",
		"DB::Exception: (total) memory limit exceeded",
	} {
		if got := exploreQueryError(errors.New(raw)); got != heavy {
			t.Errorf("%q -> %q", raw, got)
		}
	}
	if got := exploreQueryError(errors.New("chdb query: Code: 47. DB::Exception: Unknown identifier x")); got != "Unknown identifier x" {
		t.Errorf("other error -> %q", got)
	}
}
