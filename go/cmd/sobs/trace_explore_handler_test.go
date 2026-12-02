package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/sobs/sobs/internal/store"
	"github.com/sobs/sobs/internal/store/storetest"
)

type traceExploreCall struct {
	sql  string
	args []any
}

// traceExploreRender serves one request with the real template. answer maps an SQL substring to
// its result; only the explorer's own queries are recorded, not the layout's settings reads.
func traceExploreRender(t *testing.T, method, target string, answer map[string]*store.Result, fail map[string]error) (*httptest.ResponseRecorder, []traceExploreCall) {
	t.Helper()
	var calls []traceExploreCall
	db := &storetest.FakeDB{ExecuteFunc: func(q string, params ...any) (*store.Result, error) {
		if !strings.Contains(q, "otel_traces") && !strings.Contains(q, "sobs_log_attr_keys") {
			return &store.Result{}, nil
		}
		calls = append(calls, traceExploreCall{q, params})
		for part, err := range fail {
			if strings.Contains(q, part) {
				return nil, err
			}
		}
		for part, res := range answer {
			if strings.Contains(q, part) {
				return res, nil
			}
		}
		return &store.Result{}, nil
	}}
	s := &server{cfg: config{TemplateDir: "../../../templates"}, db: db}
	rec := httptest.NewRecorder()
	s.handleViewTraceExplore(rec, httptest.NewRequest(method, target, nil))
	return rec, calls
}

func traceExploreContains(t *testing.T, body string, want, absent []string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(body, w) {
			t.Errorf("page lacks %q", w)
		}
	}
	for _, a := range absent {
		if strings.Contains(body, a) {
			t.Errorf("page has unexpected %q", a)
		}
	}
}

func traceExploreSpanResult(n int) *store.Result {
	row := []any{"2026-03-29 12:00:01.000000000", "abc123", "s1", `"><script>x()</script>`, "api",
		"SERVER", "1234567", "STATUS_CODE_ERROR", "boom", "GET"}
	rows := make([][]any, n)
	for i := range rows {
		rows[i] = row
	}
	return storetest.Result([]string{"ts", "tid", "sid", "name", "svc", "kind", "dur_ns", "status", "status_msg", "c1"}, rows...)
}

func TestTraceExploreHandlerSpans(t *testing.T) {
	rec, calls := traceExploreRender(t, "GET",
		"/traces/explore?q=service%3Aapi&cols=user.id&limit=1&offset=1&range=4h",
		map[string]*store.Result{
			"AS dur_ns":          traceExploreSpanResult(2),
			"LIMIT 5 BY":         storetest.Result([]string{"fi", "fv", "n"}, []any{1.0, "api", 7.0}, []any{3.0, "weird", 2.0}),
			"sobs_log_attr_keys": storetest.Result([]string{"AttrKey"}, []any{"user.id"}),
		}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("code %d: %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	traceExploreContains(t, body, []string{
		`value="service:api"`, `list="kv-keys"`, `<datalist id="kv-keys">`, `<option value="@user.id">`,
		`trace_id=abc123`, "2026-03-29 12:00:01.000", "1.23", `title="boom"`, "<td>GET</td>", "<th>@user.id</th>",
		"&lt;script&gt;", "Past 4 hours", "weird",
		// Facet +/- links keep the other params, drop offset and parenthesize q.
		`href="?cols=user.id&amp;limit=1&amp;q=%28service%3Aapi%29+service%3Aapi&amp;range=4h"`,
		`href="?cols=user.id&amp;limit=1&amp;q=%28service%3Aapi%29+-service%3Aapi&amp;range=4h"`,
		// Pagination: the extra row means Next.
		"offset=2", ">Next<", ">Previous<",
		// The query bar keeps the other params.
		`<input type="hidden" name="cols" value="user.id">`,
		`<input type="hidden" name="range" value="4h">`, `role="search"`,
		// Time pill: label, the other ranges, custom range.
		`class="sobs-pill`, `range=24h`, `aria-current="true"`, "Custom range",
		// Rail: value text is the include link, exclude is a hover action with a label.
		`aria-label="Include service api">api</a>`, `<span class="sobs-hover-actions"><a href="?cols=user.id`,
		`aria-label="Exclude service api"`,
		// Rows.
		` sobs-rows">`, `<tr class="sobs-row"`, `data-lvl="error"`, `data-svc="api"`,
		`data-ts-format="short"`, `data-utc-ts="2026-03-29 12:00:01.000"`, `>Error</td>`,
	}, []string{"<script>x()", "Include kind weird", `name="offset"`, "No spans match",
		"STATUS_CODE_", ">error</td>", "sobs-strip"})
	if !strings.Contains(body, `class="nav-link active" title="Traces"`) {
		t.Errorf("the Traces nav item is not highlighted")
	}
	if n := strings.Count(body, "trace_id=abc123"); n != 1 {
		t.Errorf("rows rendered = %d, want 1 (limit)", n)
	}
	if len(calls) != 3 {
		t.Fatalf("calls = %d, want list, facets, keys: %v", len(calls), calls)
	}
	for _, c := range calls {
		if strings.Contains(c.sql, "user.id") || strings.Contains(c.sql, "'api'") {
			t.Errorf("user value spliced into SQL: %s", c.sql)
		}
		if n := strings.Count(c.sql, "?"); n != len(c.args) {
			t.Errorf("%d placeholders for %d args: %s", n, len(c.args), c.sql)
		}
	}
	if got := calls[0].args; got[0] != "user.id" || got[len(got)-2] != 2 || got[len(got)-1] != 1 {
		t.Errorf("list args = %v", got)
	}
}

func traceExploreTraceAnswers() map[string]*store.Result {
	return map[string]*store.Result{
		"AS matched": storetest.Result([]string{"tid", "first_ts", "max_ns", "matched"},
			[]any{"rooted", "2026-03-29 12:00:00.000000000", "9", 3},
			[]any{"orphan", "2026-03-29 12:00:00.000000000", "8", 1}),
		"AS root_count": storetest.Result([]string{"tid", "start_ts", "trace_ns", "span_count", "err_count",
			"svc_count", "root_count", "root_svc", "root_name", "first_svc", "first_name"},
			[]any{"rooted", "2026-03-29 11:59:00.000000000", "2500000", "4", 1.0, "2", 1.0, "edge", "GET /root", "db", "early"},
			[]any{"orphan", "2026-03-29 11:58:00.000000000", "1000000", "2", 0.0, "1", 0.0, "", "", "worker", "consume"}),
	}
}

func TestTraceExploreHandlerTraces(t *testing.T) {
	rec, calls := traceExploreRender(t, "GET", "/traces/explore?list=traces&sort=duration",
		traceExploreTraceAnswers(), nil)
	body := rec.Body.String()
	traceExploreContains(t, body, []string{
		"trace_id=rooted", "GET /root", "2.50", "consume", "(no root)", "slowest matching span",
		"3 matched", "list=spans",
	}, []string{">early<", ">Next<", ">Previous<"})
	if n := strings.Count(body, "(no root)"); n != 1 {
		t.Errorf("(no root) count = %d, want 1", n)
	}
	if len(calls) != 4 || !strings.Contains(calls[1].sql, "TraceId IN (?,?)") ||
		!slices.Equal(calls[1].args[:2], []any{"rooted", "orphan"}) {
		t.Errorf("calls = %v", calls)
	}

	// No matches: no stats query, and the empty state offers a way out.
	rec, calls = traceExploreRender(t, "GET", "/traces/explore?list=traces&q=service%3Anone", nil, nil)
	traceExploreContains(t, rec.Body.String(),
		[]string{"No traces match", "Search the last 24 hours", "Clear the query"}, nil)
	if len(calls) != 3 {
		t.Errorf("calls = %v", calls)
	}

	// A 7 day window is not offered the narrower one.
	rec, _ = traceExploreRender(t, "GET", "/traces/explore?range=7d", nil, nil)
	traceExploreContains(t, rec.Body.String(), []string{"No spans match"}, []string{"Search the last 24 hours"})
}

func TestTraceExploreHandlerBadInput(t *testing.T) {
	for target, want := range map[string]string{
		"/traces/explore?q=duration%3A5": "position",
		"/traces/explore?from_ts=later":  "Invalid time value",
	} {
		rec, calls := traceExploreRender(t, "GET", target, nil, nil)
		if rec.Code != http.StatusOK {
			t.Errorf("%s: code %d", target, rec.Code)
		}
		traceExploreContains(t, rec.Body.String(),
			[]string{want, `role="alert"`, "<datalist"}, []string{"No spans match"})
		if len(calls) != 0 {
			t.Errorf("%s: ran %v", target, calls)
		}
	}
}

func TestTraceExploreHandlerQueryError(t *testing.T) {
	timeout := errors.New("chdb query: Code: 159. DB::Exception: Timeout exceeded")
	rec, calls := traceExploreRender(t, "GET", "/traces/explore", nil, map[string]error{"AS dur_ns": timeout})
	if rec.Code != http.StatusOK {
		t.Fatalf("code %d", rec.Code)
	}
	traceExploreContains(t, rec.Body.String(), []string{"query too heavy"}, []string{"No spans match"})
	// A failed list query skips the facet scan; the key catalog still runs.
	if len(calls) != 2 {
		t.Errorf("calls = %v", calls)
	}

	// Each later query can fail on its own.
	for _, failing := range []string{"AS root_count", "LIMIT 5 BY"} {
		rec, _ := traceExploreRender(t, "GET", "/traces/explore?list=traces",
			traceExploreTraceAnswers(), map[string]error{failing: errors.New("kaput")})
		if rec.Code != http.StatusOK {
			t.Errorf("%s: code %d", failing, rec.Code)
		}
		traceExploreContains(t, rec.Body.String(), []string{"kaput"}, []string{"No traces match"})
	}
}

func TestTraceExploreHandlerParamsFallBack(t *testing.T) {
	_, calls := traceExploreRender(t, "GET",
		"/traces/explore?scope=x&list=y&sort=Timestamp%3BDROP&range=9y", nil, nil)
	if len(calls) == 0 || !strings.Contains(calls[0].sql, "AS dur_ns") ||
		!strings.Contains(calls[0].sql, "ORDER BY ts DESC") || strings.Contains(calls[0].sql, entrySpanPredicate) ||
		strings.Contains(calls[0].sql, "DROP") {
		t.Errorf("calls = %v", calls)
	}
	// The add-a-facet form repeats facets=; every occurrence counts.
	rec, _ := traceExploreRender(t, "GET", "/traces/explore?facets=a&facets=%40b", nil, nil)
	traceExploreContains(t, rec.Body.String(), []string{">@a</summary>", ">@b</summary>"}, nil)
}

func TestTraceExploreRoute(t *testing.T) {
	for _, method := range []string{"POST", "DELETE", "OPTIONS"} {
		rec, calls := traceExploreRender(t, method, "/traces/explore", nil, nil)
		if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET, HEAD" || len(calls) != 0 {
			t.Errorf("%s: %d allow=%q calls=%d", method, rec.Code, rec.Header().Get("Allow"), len(calls))
		}
	}
	s := &server{mux: http.NewServeMux()}
	s.routes()
	if _, pattern := s.mux.Handler(httptest.NewRequest("GET", "/traces/explore", nil)); pattern != "/traces/explore" {
		t.Errorf("route pattern = %q", pattern)
	}
	if endpointPaths["view_trace_explore"] != "/traces/explore" {
		t.Errorf("url_for entry = %q", endpointPaths["view_trace_explore"])
	}
}
