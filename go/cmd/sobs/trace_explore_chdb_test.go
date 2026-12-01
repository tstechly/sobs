//go:build chdb

// Runs compiled key:value queries on a real chDB store and asserts the exact matched span ids
// (spec 05 §7.4). SQL-text tests can't show what the SQL means. Run with:
//
//	CHDB_LIB_PATH=/path/to/libchdb.so go test -tags chdb -run TraceExplore ./cmd/sobs/
package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/sobs/sobs/internal/store"
)

// openTraceExploreStore returns a temp store with the app schema.
func openTraceExploreStore(t *testing.T) store.DB {
	t.Helper()
	db, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	for _, stmt := range splitSQLStatements(schemaSQL) {
		if _, err := db.Execute(stmt); err != nil {
			t.Fatalf("schema: %v\n%.120s", err, stmt)
		}
	}
	return db
}

func TestTraceExploreKVSemantics(t *testing.T) {
	db := openTraceExploreStore(t)

	type attrs = map[string]string
	const (
		ms = 1_000_000
		s  = 1_000 * ms
	)
	span := func(id, trace, parent, service, name, kind, status string, dur int, span, resource attrs) map[string]any {
		return map[string]any{
			"Timestamp": "2026-01-02 12:00:00.000000000", "TraceId": trace, "SpanId": id,
			"ParentSpanId": parent, "ServiceName": service, "SpanName": name, "SpanKind": kind,
			"StatusCode": "STATUS_CODE_" + status, "Duration": dur,
			"SpanAttributes": span, "ResourceAttributes": resource,
		}
	}
	rows := []map[string]any{
		// Trace aaa: rooted, all inside the window.
		span("s01", "aaa", "", "api", "GET /checkout", "SERVER", "OK", 300*ms,
			attrs{"http.method": "GET", "http.status_code": "200", "http.route": "/checkout"},
			attrs{"deployment.environment.name": "prod", "service.version": "1.4.2"}),
		span("s02", "aaa", "s01", "api", "SELECT cart", "CLIENT", "UNSET", 1*s,
			attrs{"http.request.method": "POST", "http.response.status_code": "503", "note": "100%"},
			attrs{"deployment.environment": "prod"}),
		span("s03", "aaa", "s01", "api-gateway", "POST /pay", "PRODUCER", "ERROR", 5*s,
			attrs{"http.status_code": "500", "note": "100x", "url.full": "https://x/y"}, attrs{}),
		span("s04", "aaa", "s01", "worker", "consume_job", "CONSUMER", "UNSET", 250*ms,
			attrs{"http.status_code": "abc", "note": "a_b"},
			// The new env key wins over the deprecated one.
			attrs{"deployment.environment.name": "staging", "deployment.environment": "prod", "service.version": "2.0.0"}),
		span("s05", "aaa", "s04", "worker", "consumeXjob", "INTERNAL", "UNSET", 5*s+1,
			attrs{"note": "aXb"}, attrs{}),
		// Trace bbb: no root span at all.
		span("s06", "bbb", "gone", "web", "it's ok?", "SERVER", "UNSET", 10*ms,
			attrs{"note": "it's a?b", "http.url": "https://x/y"}, attrs{}),
		span("s07", "bbb", "s06", "web", `C:\tmp`, "INTERNAL", "UNSET", 20*ms,
			attrs{"note": `C:\tmp`, "http.status_code": "400"}, attrs{}),
		span("s08", "bbb", "s06", "web", "star", "INTERNAL", "UNSET", 30*ms,
			attrs{"note": "*", "http.status_code": "450"}, attrs{}),
		// Trace ccc: the root (s09, moved below) starts 30 minutes before the window.
		span("s09", "ccc", "", "api", "GET /checkout", "SERVER", "ERROR", 2000*s,
			attrs{"http.status_code": "500"}, attrs{"deployment.environment.name": "prod"}),
		span("s10", "ccc", "s09", "billing", "charge", "CLIENT", "OK", 40*ms,
			attrs{"http.status_code": "499"}, attrs{}),
		span("s11", "ccc", "s09", "billing", "refund", "INTERNAL", "UNSET", 50*ms,
			attrs{"http.response.status_code": "-1", "note": `\' OR 1=1 --`}, attrs{}),
		span("s12", "ccc", "s09", "billing", "audit", "INTERNAL", "UNSET", 60*ms,
			attrs{"http.status_code": "399", "service": "shadow", "note": ""}, attrs{}),
	}
	rows[2]["StatusMessage"] = "Card Declined"
	rows[8]["Timestamp"] = "2026-01-02 11:00:00.000000000"
	if _, err := db.InsertJSONEachRow("otel_traces", rows); err != nil {
		t.Fatalf("insert: %v", err)
	}

	var all []string // every span inside the window
	for _, r := range rows {
		if id := r["SpanId"].(string); id != "s09" {
			all = append(all, id)
		}
	}
	except := func(ids string) string {
		drop := strings.Fields(ids)
		return strings.Join(slices.DeleteFunc(slices.Clone(all), func(id string) bool {
			return slices.Contains(drop, id)
		}), " ")
	}

	// match runs q behind a time window that has its own `?` arg, as the explorer will.
	match := func(t *testing.T, q string) string {
		t.Helper()
		cond, args, err := compileKV(q, traceKVProfile)
		if err != nil {
			t.Fatalf("compile %q: %v", q, err)
		}
		sql := "SELECT SpanId FROM otel_traces WHERE Timestamp >= toDateTime64(?, 9)"
		if cond != "" {
			sql += " AND " + cond
		}
		res, err := db.Execute(sql+" ORDER BY SpanId", append([]any{"2026-01-02 11:30:00"}, args...)...)
		if err != nil {
			t.Fatalf("execute %q: %v\n%s %v", q, err, sql, args)
		}
		var ids []string
		for _, m := range rowMaps(res) {
			ids = append(ids, cStr(m, "SpanId"))
		}
		return strings.Join(ids, " ")
	}
	check := func(q, want string) {
		t.Helper()
		if got := match(t, q); got != want {
			t.Errorf("q=%q\n got  [%s]\n want [%s]", q, got, want)
		}
	}

	for _, c := range []struct{ q, want string }{
		{"", strings.Join(all, " ")},
		// Free text: span name or status message, case-insensitive, `*` stripped.
		{"CHECKOUT", "s01"},
		{"check*out", "s01"},
		{"declined", "s03"},
		{`"it's ok?"`, "s06"},
		// service: equality, LIKE, IN, negation.
		{"service:api", "s01 s02"},
		{"Service:API", ""},
		{"service:api*", "s01 s02 s03"},
		{"service:(api OR worker)", "s01 s02 s04 s05"},
		{"service:(api-* OR bill*)", "s03 s10 s11 s12"},
		{"-service:api", except("s01 s02")},
		{"NOT service:api", except("s01 s02")},
		{`resource:"GET /checkout"`, "s01"},
		{"name:consume_*", "s04"}, // `_` is literal, so consumeXjob stays out
		{"status:error", "s03"},
		{"status:OK", "s01 s10"},
		{"kind:server", "s01 s06"},
		{"kind:(producer OR consumer)", "s03 s04"},
		// Ids.
		{"trace_id:BBB", "s06 s07 s08"},
		{"span_id:S05", "s05"},
		{"parent_id:S04", "s05"},
		{`parent_id:""`, "s01"}, // bbb has no root; ccc's root is outside the window
		// env and version.
		{"env:prod", "s01 s02"},
		{"env:staging", "s04"},
		{"env:*", "s01 s02 s04"},
		{"version:1.4.2", "s01"},
		{"version:*", "s01 s04"},
		// Duration bounds are in nanoseconds.
		{"duration:>250ms", "s01 s02 s03 s05"},
		{"duration:>=250ms", "s01 s02 s03 s04 s05"},
		{"duration:[1s TO 5s]", "s02 s03"},
		{"duration:<=20ms", "s06 s07"},
		{"duration:5000000001ns", "s05"},
		// Attributes.
		{"@http.route:/checkout", "s01"},
		{"http.route:/checkout", "s01"},
		{"-@http.route:/checkout", except("s01")},
		{"@http.route:*", "s01"},
		{"@service:shadow", "s12"},
		{`@note:""`, "s01 s10 s12"}, // keyless spans and the empty value
		// HTTP semconv aliases, both directions.
		{"@http.method:GET", "s01"},
		{"@http.request.method:GET", "s01"},
		{"@http.method:POST", "s02"},
		{"@http.request.method:POST", "s02"},
		{"@http.method:*", "s01 s02"},
		{"@http.request.method:*", "s01 s02"},
		{"@http.url:https://x/y", "s03 s06"},
		{"@url.full:https://x/y", "s03 s06"},
		{"@http.url:https*", "s03 s06"},
		{"@http.status_code:503", "s02"},
		{"@http.response.status_code:200", "s01"},
		{"@http.status_code:(200 OR 503)", "s01 s02"},
		// Numbers stored as strings. Missing and non-numeric values never match, so NOT keeps them.
		{"@http.status_code:>=500", "s02 s03"},
		{"@http.response.status_code:>=500", "s02 s03"},
		{"-@http.status_code:>=500", except("s02 s03")},
		{"@http.status_code:[400 TO 499]", "s07 s08 s10"},
		{"-@http.status_code:[400 TO 499]", except("s07 s08 s10")},
		{"@http.status_code:<0", "s11"},
		{"@http.status_code:-1", "s11"},
		// Literal %, _, \ and * survive LIKE escaping and inlineParams.
		{"@note:100%*", "s02"},
		{"@note:a_b*", "s04"},
		{`@note:C:\*`, "s07"},
		{`@note:"*"`, "s08"},
		{`@note:("*" OR 100*)`, "s02 s03 s08"},
		// A `?` or a quote in one value must not shift later args.
		{`@note:"it's a?b" service:web`, "s06"},
		// Precedence.
		{"service:web kind:server OR status:error", "s03 s06"},
		{"service:web (kind:server OR status:error)", "s06"},
		{"-(service:web OR service:billing)", "s01 s02 s03 s04 s05"},
	} {
		check(c.q, c.want)
	}

	// kvTerm round trip on real data: each nasty value finds exactly its own span.
	for _, r := range rows {
		note, ok := r["SpanAttributes"].(attrs)["note"]
		if !ok || note == "" {
			continue
		}
		check(kvTerm("@note", note, false), r["SpanId"].(string))
		check(kvTerm("@note", note, true), except(r["SpanId"].(string)))
	}

	// kvAppend narrows a query with a top-level OR.
	const orQuery = "status:error OR kind:server"
	check(orQuery, "s01 s03 s06")
	narrowed, ok := kvAppend(orQuery, kvTerm("service", "web", false), traceKVProfile)
	if !ok {
		t.Fatalf("kvAppend rejected %q", orQuery)
	}
	check(narrowed, "s06")
}
