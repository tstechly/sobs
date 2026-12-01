//go:build chdb

// Runs every /traces/explore builder (spec 05 §4) on a real chDB store and asserts rows through
// the view-model mapping, so column names and JSON types are covered along with the SQL.
package main

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestTraceExplorePageSQL(t *testing.T) {
	db := openTraceExploreStore(t)
	s := &server{db: db}

	type attrs = map[string]string
	span := func(ts, id, trace, parent, service, name, status string, durNS int, a, resource attrs) map[string]any {
		return map[string]any{
			"Timestamp": "2026-01-02 " + ts, "TraceId": trace, "SpanId": id, "ParentSpanId": parent,
			"ServiceName": service, "SpanName": name, "SpanKind": "INTERNAL", // ingest stores the bare name
			"StatusCode": "STATUS_CODE_" + status, "Duration": durNS,
			"SpanAttributes": a, "ResourceAttributes": resource,
		}
	}
	rows := []map[string]any{
		// ccc: the root starts 30 minutes before the window and ends inside it.
		span("11:00:00", "c0", "ccc", "", "api", "GET /old", "ERROR", 3700e9, attrs{}, attrs{}),
		span("12:00:01", "c1", "ccc", "c0", "billing", "charge", "OK", 40e6,
			attrs{"color": "c1"}, attrs{}),
		span("12:00:02", "a0", "aaa", "", "api", "GET /home", "OK", 300e6,
			attrs{"http.method": "GET", "http.status_code": "200", "color": "c2"},
			attrs{"deployment.environment.name": "prod", "service.version": "1.4.2"}),
		span("12:00:03", "a1", "aaa", "a0", "worker", "job", "ERROR", 5e9,
			attrs{"http.request.method": "POST", "http.response.status_code": "503", "color": "c3"},
			attrs{"deployment.environment": "prod"}),
		// bbb: no root span.
		span("12:00:04", "b1", "bbb", "gone", "web", "first", "UNSET", 10e6,
			attrs{"color": "c4"}, attrs{}),
		span("12:00:05", "b2", "bbb", "b1", "db", "second", "UNSET", 20e6,
			attrs{"color": "c5"}, attrs{}),
		span("12:00:06", "b3", "bbb", "b1", "db", "third", "UNSET", 30e6,
			attrs{"color": "c6"}, attrs{}),
	}
	rows[4]["SpanKind"] = "SERVER" // b1 is an entry span with a parent
	if _, err := db.InsertJSONEachRow("otel_traces", rows); err != nil {
		t.Fatalf("insert: %v", err)
	}
	keyRow := func(recordType, key string, deleted int) map[string]any {
		return map[string]any{"RecordType": recordType, "AttrKey": key, "IsDeleted": deleted, "Version": 1}
	}
	if _, err := db.InsertJSONEachRow("sobs_log_attr_keys", []map[string]any{
		keyRow("span", "color", 0), keyRow("resource", "service.version", 0),
		keyRow("log", "log.only", 0), keyRow("span", "dropped", 1),
	}); err != nil {
		t.Fatalf("insert keys: %v", err)
	}

	from := time.Date(2026, 1, 2, 11, 30, 0, 0, time.UTC)
	to := from.Add(time.Hour)
	const inWindow = 6 // every span but c0
	params := func(list string) exploreParams {
		return exploreParams{scope: "all", list: list, sort: "ts", limit: 50}
	}
	filter := func(t *testing.T, scope, q string) exploreFilter {
		t.Helper()
		f, err := compileExploreFilter(scope, q)
		if err != nil {
			t.Fatalf("compile %q: %v", q, err)
		}
		return f
	}
	list := func(t *testing.T, p exploreParams, scope, q string) ([]map[string]any, bool) {
		t.Helper()
		got, more, err := s.exploreList(p, filter(t, scope, q), from, to)
		if err != nil {
			t.Fatalf("list q=%q: %v", q, err)
		}
		out := make([]map[string]any, len(got))
		for i, row := range got {
			out[i] = row.(map[string]any)
		}
		return out, more
	}
	column := func(rows []map[string]any, key string) string {
		values := make([]string, len(rows))
		for i, row := range rows {
			values[i] = fmt.Sprint(row[key])
		}
		return strings.Join(values, ",")
	}
	expect := func(t *testing.T, what string, got, want any) {
		t.Helper()
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s = %v, want %v", what, got, want)
		}
	}

	t.Run("span list", func(t *testing.T) {
		p := params("spans")
		// An aliased key and a plain one: their args come before the window args.
		p.cols = []string{"http.method", "color"}
		got, more := list(t, p, "all", "")
		expect(t, "names", column(got, "name"), "third,second,first,job,GET /home,charge")
		expect(t, "more", more, false)
		if len(got) != inWindow {
			t.FailNow()
		}
		expect(t, "a1 cols", got[3]["cols"], []any{"POST", "c3"})
		for key, want := range map[string]any{
			"ts": "2026-01-02 12:00:03.000", "trace_id": "aaa", "service": "worker",
			"duration_ms": "5000.00", "status": "error",
		} {
			expect(t, key, got[3][key], want)
		}

		p.sort, p.limit, p.offset = "duration", 2, 2
		got, more = list(t, p, "all", "")
		expect(t, "duration page 2", column(got, "name"), "charge,third")
		expect(t, "more", more, true)

		got, _ = list(t, params("spans"), "entry", "")
		// A SERVER span with a parent, and a root.
		expect(t, "entry spans", column(got, "name"), "first,GET /home")
	})

	t.Run("trace list", func(t *testing.T) {
		got, more := list(t, params("traces"), "all", "")
		expect(t, "ids", column(got, "trace_id"), "bbb,aaa,ccc")
		expect(t, "more", more, false)
		want := []map[string]any{
			// No root: names come from the earliest span.
			{"no_root": true, "root_service": "web", "root_name": "first", "matched": "3",
				"spans": "3", "errors": 0, "services": "2", "duration_ms": "2030.00"},
			{"no_root": false, "root_service": "api", "root_name": "GET /home", "matched": "2",
				"spans": "2", "errors": 1, "services": "2", "duration_ms": "6000.00"},
			// The padded window finds the root that the match query cannot see.
			{"no_root": false, "root_service": "api", "root_name": "GET /old", "matched": "1",
				"spans": "2", "errors": 1, "services": "2", "duration_ms": "3700000.00",
				"ts": "2026-01-02 11:00:00.000"},
		}
		for i := range min(len(got), len(want)) {
			for key, value := range want[i] {
				expect(t, fmt.Sprint(got[i]["trace_id"], " ", key), got[i][key], value)
			}
		}

		p := params("traces")
		p.sort, p.limit = "duration", 1
		got, more = list(t, p, "all", "")
		expect(t, "longest span first", column(got, "trace_id"), "aaa")
		expect(t, "more", more, true)

		got, _ = list(t, params("traces"), "entry", "status:error")
		expect(t, "no match", len(got), 0)
	})

	t.Run("facets and their links", func(t *testing.T) {
		ctx := map[string]any{}
		p := params("spans")
		p.facets = []string{"color", "service.version"}
		if err := s.exploreRun(ctx, p, filter(t, "all", ""), from, to, url.Values{}); err != nil {
			t.Fatalf("run: %v", err)
		}
		blocks := map[string]string{}
		linked := 0
		for _, b := range ctx["facets"].([]any) {
			block := b.(map[string]any)
			key := block["key"].(string)
			var summary []string
			for _, v := range block["rows"].([]any) {
				value := v.(map[string]any)
				count := value["count"].(int)
				summary = append(summary, fmt.Sprintf("%v=%d", value["value"], count))
				// Each +/- link must select exactly the spans the facet counted, or the rest.
				for name, want := range map[string]int{"include_url": count, "exclude_url": inWindow - count} {
					link := value[name].(string)
					if link == "" {
						continue
					}
					u, err := url.Parse(link)
					if err != nil {
						t.Fatalf("link %q: %v", link, err)
					}
					q := u.Query().Get("q")
					got, _ := list(t, params("spans"), "all", q)
					expect(t, "rows for q="+q, len(got), want)
					linked++
				}
			}
			blocks[key] = strings.Join(summary, " ")
		}
		for key, want := range map[string]string{
			// Six names and six colors: LIMIT 5 BY keeps five of each.
			"resource": "GET /home=1 charge=1 first=1 job=1 second=1",
			"@color":   "c1=1 c2=1 c3=1 c4=1 c5=1",
			"service":  "db=2 api=1 billing=1 web=1 worker=1",
			"status":   "unset=3 ok=2 error=1",
			"kind":     "internal=5 server=1",
			"env":      "prod=2",
			"version":  "1.4.2=1",
			// The semconv aliases count both spellings.
			"@http.method":      "GET=1 POST=1",
			"@http.status_code": "200=1 503=1",
			"@service.version":  "",
		} {
			expect(t, "facet "+key, blocks[key], want)
		}
		if linked < 40 {
			t.Errorf("followed only %d facet links", linked)
		}

		// Facets honor scope and q.
		ctx = map[string]any{}
		if err := s.exploreRun(ctx, params("traces"), filter(t, "entry", "env:prod"), from, to, url.Values{}); err != nil {
			t.Fatalf("filtered run: %v", err)
		}
		service := ctx["facets"].([]any)[0].(map[string]any)["rows"].([]any)
		expect(t, "filtered service values", len(service), 1)
		if len(service) == 1 {
			expect(t, "filtered service facet", service[0].(map[string]any)["value"], "api")
		}
	})

	t.Run("key catalog", func(t *testing.T) {
		got, err := s.exploreQuery(exploreKeyCatalogSQL())
		if err != nil {
			t.Fatalf("catalog: %v", err)
		}
		options := exploreKeyOptions(got)
		for key, want := range map[string]bool{
			"@color": true, "@service.version": true, "@log.only": false, "@dropped": false,
		} {
			expect(t, "option "+key, slices.Contains(options, any(key)), want)
		}
	})

	// The SETTINGS caps are enforced, and chDB's real error text maps to the page message.
	t.Run("query caps", func(t *testing.T) {
		sql, args := exploreFacetSQL(exploreFacetKeys(nil), filter(t, "all", ""), from, to)
		for _, c := range []struct{ setting, tiny string }{
			{fmt.Sprintf("max_memory_usage = %d", exploreMaxMemoryBytes), "max_memory_usage = 1"},
			{fmt.Sprintf("max_execution_time = %d", exploreMaxExecutionS), "max_execution_time = 0.000001"},
		} {
			capped := strings.Replace(sql, c.setting, c.tiny, 1)
			if capped == sql {
				t.Fatalf("setting %q is not in %s", c.setting, sql)
			}
			_, err := s.exploreQuery(capped, args)
			if err == nil {
				t.Errorf("%s: query succeeded", c.tiny)
				continue
			}
			t.Logf("%s: %v", c.tiny, err)
			expect(t, c.tiny, exploreQueryError(err), "query too heavy, narrow the time window or add service:…")
		}
	})
}
