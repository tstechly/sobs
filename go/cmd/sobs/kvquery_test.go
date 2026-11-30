package main

import (
	"reflect"
	"strings"
	"testing"
)

const (
	kvFree    = "positionCaseInsensitiveUTF8(SpanName, ?) > 0 OR positionCaseInsensitiveUTF8(StatusMessage, ?) > 0"
	kvEnvSQL  = "if(mapContains(ResourceAttributes, ?), ResourceAttributes[?], ResourceAttributes[?])"
	kvAttr    = "SpanAttributes[?]"
	kvAliased = "if(mapContains(SpanAttributes, ?), SpanAttributes[?], SpanAttributes[?])"
)

// kvArgs keeps the table rows short.
func kvArgs(v ...any) []any { return v }

func TestCompileKV(t *testing.T) {
	envArgs := []any{"deployment.environment.name", "deployment.environment.name", "deployment.environment"}
	cases := []struct {
		in   string
		sql  string
		args []any
	}{
		// blank
		{"", "", nil},
		{" \t\n", "", nil},

		// free text
		{"checkout", "(" + kvFree + ")", kvArgs("checkout", "checkout")},
		{`"two words"`, "(" + kvFree + ")", kvArgs("two words", "two words")},
		{"che*ck*", "(" + kvFree + ")", kvArgs("check", "check")},
		{`"a*b"`, "(" + kvFree + ")", kvArgs("a*b", "a*b")},
		// an empty needle matches every row
		{"*", "(" + kvFree + ")", kvArgs("", "")},
		{`""`, "(" + kvFree + ")", kvArgs("", "")},
		{`"https://x"`, "(" + kvFree + ")", kvArgs("https://x", "https://x")},
		{"a,b:c", "(" + kvFree + ")", kvArgs("a,b:c", "a,b:c")},
		{"@:x", "(" + kvFree + ")", kvArgs("@:x", "@:x")},
		// the documented trap: a bare URL is key https, value //x
		{"https://x", "(" + kvAttr + " = ?)", kvArgs("https", "//x")},

		// reserved string fields
		{"service:api", "(ServiceName = ?)", kvArgs("api")},
		{"Service:API", "(ServiceName = ?)", kvArgs("API")},
		{"service:api*", "(ServiceName LIKE ?)", kvArgs("api%")},
		{`service:a%_\*`, "(ServiceName LIKE ?)", kvArgs(`a\%\_\\%`)},
		{`service:a%_\`, "(ServiceName = ?)", kvArgs(`a%_\`)},
		{"service:(a OR b)", "(ServiceName IN (?, ?))", kvArgs("a", "b")},
		{`service:( a OR "b c" )`, "(ServiceName IN (?, ?))", kvArgs("a", "b c")},
		{"service:(a)", "(ServiceName IN (?))", kvArgs("a")},
		{`service:(a_* OR b_ OR "c*")`, "(ServiceName LIKE ? OR ServiceName LIKE ? OR ServiceName LIKE ?)",
			kvArgs(`a\_%`, `b\_`, "c*")},
		{`service:"*"`, "(ServiceName = ?)", kvArgs("*")},
		{`service:"a*"`, "(ServiceName = ?)", kvArgs("a*")},
		{"service:*", "(ServiceName != ?)", kvArgs("")},
		{"-service:api", "(NOT (ServiceName = ?))", kvArgs("api")},
		{"NOT service:api", "(NOT (ServiceName = ?))", kvArgs("api")},
		{`resource:"GET /x"`, "(SpanName = ?)", kvArgs("GET /x")},
		{"resource_name:x", "(SpanName = ?)", kvArgs("x")},
		{"name:x", "(SpanName = ?)", kvArgs("x")},
		{"operation:x", "(SpanName = ?)", kvArgs("x")},

		// quoted escapes; any other backslash is literal
		{`service:"a\"b\\c\d"`, "(ServiceName = ?)", kvArgs(`a"b\c\d`)},

		// enums
		{"status:error", "(StatusCode = ?)", kvArgs("STATUS_CODE_ERROR")},
		{"status:OK", "(StatusCode = ?)", kvArgs("STATUS_CODE_OK")},
		{"status:Unset", "(StatusCode = ?)", kvArgs("STATUS_CODE_UNSET")},
		{"status:(error OR ok)", "(StatusCode IN (?, ?))", kvArgs("STATUS_CODE_ERROR", "STATUS_CODE_OK")},
		{"kind:server", "(SpanKind = ?)", kvArgs("SERVER")},
		{"kind:Client", "(SpanKind = ?)", kvArgs("CLIENT")},
		{"kind:producer", "(SpanKind = ?)", kvArgs("PRODUCER")},
		{"kind:consumer", "(SpanKind = ?)", kvArgs("CONSUMER")},
		{"kind:internal", "(SpanKind = ?)", kvArgs("INTERNAL")},

		// ids
		{"trace_id:ABC123", "(TraceId = ?)", kvArgs("abc123")},
		{"span_id:AB", "(SpanId = ?)", kvArgs("ab")},
		{`parent_id:""`, "(ParentSpanId = ?)", kvArgs("")},
		{"trace_id:(A OR B)", "(TraceId IN (?, ?))", kvArgs("a", "b")},

		// env and version
		{"env:prod", "(" + kvEnvSQL + " = ?)", append(append([]any{}, envArgs...), "prod")},
		{"env:(a* OR b)", "(" + kvEnvSQL + " LIKE ? OR " + kvEnvSQL + " LIKE ?)",
			append(append(append(append([]any{}, envArgs...), "a%"), envArgs...), "b")},
		{"version:1.4.2", "(ResourceAttributes[?] = ?)", kvArgs("service.version", "1.4.2")},

		// durations
		{"duration:>250ms", "(Duration > ?)", kvArgs(int64(250_000_000))},
		{"duration:>=1.5us", "(Duration >= ?)", kvArgs(int64(1500))},
		{"duration:<2µs", "(Duration < ?)", kvArgs(int64(2000))},
		{"duration:<=7ns", "(Duration <= ?)", kvArgs(int64(7))},
		{"duration:[1s TO 5s]", "(Duration BETWEEN ? AND ?)", kvArgs(int64(1_000_000_000), int64(5_000_000_000))},
		{"duration:[ 1m TO 1h ]", "(Duration BETWEEN ? AND ?)", kvArgs(int64(60_000_000_000), int64(3_600_000_000_000))},
		{"duration:5ms", "(Duration = ?)", kvArgs(int64(5_000_000))},
		{"duration:9223372036854775807ns", "(Duration = ?)", kvArgs(int64(9223372036854775807))},

		// attributes
		{"@http.route:/checkout", "(" + kvAttr + " = ?)", kvArgs("http.route", "/checkout")},
		{"http.route:/checkout", "(" + kvAttr + " = ?)", kvArgs("http.route", "/checkout")},
		{"@Http.Route:x", "(" + kvAttr + " = ?)", kvArgs("Http.Route", "x")},
		{"@service:x", "(" + kvAttr + " = ?)", kvArgs("service", "x")},
		{"@duration:>5", "(ifNull(toFloat64OrNull(" + kvAttr + ") > ?, 0))", kvArgs("duration", 5.0)},
		{"@http.url:https://x/y", "(" + kvAliased + " = ?)", kvArgs("http.url", "http.url", "url.full", "https://x/y")},
		{"@url.full:u", "(" + kvAliased + " = ?)", kvArgs("url.full", "url.full", "http.url", "u")},
		{"http.method:GET", "(" + kvAliased + " = ?)", kvArgs("http.method", "http.method", "http.request.method", "GET")},
		{"http.request.method:GET", "(" + kvAliased + " = ?)",
			kvArgs("http.request.method", "http.request.method", "http.method", "GET")},
		{"http.response.status_code:200", "(" + kvAliased + " = ?)",
			kvArgs("http.response.status_code", "http.response.status_code", "http.status_code", "200")},
		{"@http.route:*", "(mapContains(SpanAttributes, ?))", kvArgs("http.route")},
		{"@http.status_code:*", "(mapContains(SpanAttributes, ?) OR mapContains(SpanAttributes, ?))",
			kvArgs("http.status_code", "http.response.status_code")},
		{"-@http.route:/x", "(NOT (" + kvAttr + " = ?))", kvArgs("http.route", "/x")},
		{`@k:""`, "(" + kvAttr + " = ?)", kvArgs("k", "")},
		{"@k:a*", "(" + kvAttr + " LIKE ?)", kvArgs("k", "a%")},
		{"@k:(a OR b)", "(" + kvAttr + " IN (?, ?))", kvArgs("k", "a", "b")},
		{"@http.method:(G* OR P*)", "(" + kvAliased + " LIKE ? OR " + kvAliased + " LIKE ?)",
			kvArgs("http.method", "http.method", "http.request.method", "G%",
				"http.method", "http.method", "http.request.method", "P%")},
		{"@http.status_code:-1", "(" + kvAliased + " = ?)",
			kvArgs("http.status_code", "http.status_code", "http.response.status_code", "-1")},

		// numeric comparisons keep keyless rows under NOT
		{"@http.status_code:>=500", "(ifNull(toFloat64OrNull(" + kvAliased + ") >= ?, 0))",
			kvArgs("http.status_code", "http.status_code", "http.response.status_code", 500.0)},
		{"@x:[400 TO 499]", "(ifNull(toFloat64OrNull(" + kvAttr + ") BETWEEN ? AND ?, 0))", kvArgs("x", 400.0, 499.0)},
		{"-@x:<-1.5", "(NOT (ifNull(toFloat64OrNull(" + kvAttr + ") < ?, 0)))", kvArgs("x", -1.5)},

		// operators and precedence
		{"service:a kind:server", "((ServiceName = ?) AND (SpanKind = ?))", kvArgs("a", "SERVER")},
		{"service:a AND kind:server", "((ServiceName = ?) AND (SpanKind = ?))", kvArgs("a", "SERVER")},
		{"service:a service:b OR service:c", "(((ServiceName = ?) AND (ServiceName = ?)) OR (ServiceName = ?))",
			kvArgs("a", "b", "c")},
		{"service:a OR service:b service:c", "((ServiceName = ?) OR ((ServiceName = ?) AND (ServiceName = ?)))",
			kvArgs("a", "b", "c")},
		{"-(service:a OR service:b)", "(NOT ((ServiceName = ?) OR (ServiceName = ?)))", kvArgs("a", "b")},
		{"NOT(service:a)", "(NOT (ServiceName = ?))", kvArgs("a")},
		{"- -service:a", "(NOT (NOT (ServiceName = ?)))", kvArgs("a")},
		{"(service:a)kind:server", "((ServiceName = ?) AND (SpanKind = ?))", kvArgs("a", "SERVER")},
		{"or", "(" + kvFree + ")", kvArgs("or", "or")},
		{`"OR"`, "(" + kvFree + ")", kvArgs("OR", "OR")},
		{"ORDER", "(" + kvFree + ")", kvArgs("ORDER", "ORDER")},
		{"TO", "(" + kvFree + ")", kvArgs("TO", "TO")},
		{"service:OR", "(ServiceName = ?)", kvArgs("OR")},
	}
	for _, c := range cases {
		sql, args, err := compileKV(c.in, traceKVProfile)
		if err != nil {
			t.Errorf("%q: unexpected error %v", c.in, err)
			continue
		}
		if sql != c.sql {
			t.Errorf("%q: sql\n got %s\nwant %s", c.in, sql, c.sql)
		}
		if len(args)+len(c.args) > 0 && !reflect.DeepEqual(args, c.args) {
			t.Errorf("%q: args\n got %#v\nwant %#v", c.in, args, c.args)
		}
		if n := strings.Count(sql, "?"); n != len(args) {
			t.Errorf("%q: %d placeholders, %d args", c.in, n, len(args))
		}
		for _, bad := range []string{"'", `"`, "`", ";", "--", "/*"} {
			if strings.Contains(sql, bad) {
				t.Errorf("%q: sql contains %q: %s", c.in, bad, sql)
			}
		}
		if again, _, _ := compileKV(c.in, traceKVProfile); again != sql {
			t.Errorf("%q: not deterministic", c.in)
		}
	}
}

func TestCompileKVErrors(t *testing.T) {
	cases := []struct{ in, err string }{
		{"service:", "position 9: expected a value after 'service:'"},
		{"a service: b", "position 11: expected a value after 'service:'"},
		{"(service:)", "position 10: expected a value after 'service:'"},
		{"status:bad", "position 8: invalid status 'bad' (allowed: error, ok, unset)"},
		{"kind:(server OR x)", "position 17: invalid kind 'x' (allowed: client, consumer, internal, producer, server)"},
		{`status:""`, "position 8: invalid status '' (allowed: error, ok, unset)"},
		{"status:err*", "position 8: wildcards are not supported for status"},
		{"status:*", "position 8: wildcards are not supported for status"},
		{"trace_id:ab*", "position 10: wildcards are not supported for trace_id"},
		{"duration:*", "position 10: wildcards are not supported for duration"},
		{"duration:1*s", "position 10: wildcards are not supported for duration"},
		{"duration:250", "position 10: add a unit to duration '250' (ns, us, µs, ms, s, m, h)"},
		{"duration:>250", "position 11: add a unit to duration '250' (ns, us, µs, ms, s, m, h)"},
		{"duration:[1s TO 5]", "position 17: add a unit to duration '5' (ns, us, µs, ms, s, m, h)"},
		{"duration:5d", "position 10: invalid duration '5d'"},
		{"duration:abc", "position 10: invalid duration 'abc'"},
		{"duration:1e3ms", "position 10: invalid duration '1e3ms'"},
		{"duration:-5ms", "position 10: duration '-5ms' is negative"},
		{"duration:1.5ns", "position 10: duration '1.5ns' is not a whole number of nanoseconds"},
		{"duration:9223372036854775808ns", "position 10: duration '9223372036854775808ns' is too large"},
		{"duration:3000000h", "position 10: duration '3000000h' is too large"},
		{"@x:>NaN", "position 5: invalid number 'NaN'"},
		{"@x:>Inf", "position 5: invalid number 'Inf'"},
		{"@x:>1e3", "position 5: invalid number '1e3'"},
		{"@x:>0x10", "position 5: invalid number '0x10'"},
		{"@x:>1.", "position 5: invalid number '1.'"},
		{"@x:>.5", "position 5: invalid number '.5'"},
		{"@x:>+5", "position 5: invalid number '+5'"},
		{"@x:>" + strings.Repeat("9", 400), "position 5: invalid number '" + strings.Repeat("9", 400) + "'"},
		{"@x:> 5", "position 5: expected a value after '>'"},
		{`@x:>"5"`, `position 5: invalid number '"5"'`},
		{"service:>a", "position 9: service does not support comparisons or ranges"},
		{"env:[1 TO 2]", "position 5: env does not support comparisons or ranges"},
		{"status:>1", "position 8: status does not support comparisons or ranges"},
		{"trace_id:<1", "position 10: trace_id does not support comparisons or ranges"},
		{"@x:[1 2]", "position 7: expected 'TO' in range"},
		{"@x:[1 TO 2", "position 11: expected ']' to close the range"},
		{"@x:[ TO 2]", "position 9: expected 'TO' in range"},
		{"@x:[1 TO ]", "position 10: expected a value in range"},
		{"service:()", "position 10: expected a value in list"},
		{"service:(a b)", "position 12: expected 'OR' or ')' in list"},
		{"service:(a OR)", "position 14: expected a value in list"},
		{"service:(OR)", "position 10: expected a value in list"},
		{"service:(a", "position 11: expected 'OR' or ')' in list"},
		{`"abc`, "position 1: unterminated quoted string"},
		{`service:"abc\"`, "position 9: unterminated quoted string"},
		{`"a"b`, "position 4: expected a space or ')' after the closing quote"},
		{"(a", "position 3: expected ')'"},
		{"a)", "position 2: unmatched ')'"},
		{"()", "position 2: expected a term"},
		{"-", "position 2: expected a term"},
		{"a OR", "position 5: expected a term"},
		{"OR a", "position 1: expected a term before 'OR'"},
		{"a AND", "position 6: expected a term"},
		{"a AND OR b", "position 7: expected a term before 'OR'"},
		{"NOT", "position 4: expected a term"},
		{"AND a", "position 1: expected a term before 'AND'"},
		{"duration:>1*s", "position 11: wildcards are not supported for duration"},
		{"service:a status:bad", "position 18: invalid status 'bad' (allowed: error, ok, unset)"},
		{`service:("a`, "position 10: unterminated quoted string"},
		{"@x:[]", "position 5: expected a value in range"},
	}
	for _, c := range cases {
		sql, args, err := compileKV(c.in, traceKVProfile)
		if err == nil {
			t.Errorf("%q: no error, sql %s", c.in, sql)
			continue
		}
		if err.Error() != c.err {
			t.Errorf("%q:\n got %s\nwant %s", c.in, err, c.err)
		}
		if sql != "" || args != nil {
			t.Errorf("%q: error with sql %q args %v", c.in, sql, args)
		}
	}
}

func TestCompileKVLimits(t *testing.T) {
	list := func(n int) string { return "service:(" + strings.TrimSuffix(strings.Repeat("a OR ", n), " OR ") + ")" }
	parens := func(n int) string { return strings.Repeat("(", n) + "a" + strings.Repeat(")", n) }
	cases := []struct {
		name, ok, bad, err string
	}{
		{"bytes", strings.Repeat("a", 2048), strings.Repeat("a", 2049),
			"position 2049: query is longer than 2048 bytes"},
		{"terms", strings.Repeat("a ", 64), strings.Repeat("a ", 65),
			"position 129: more than 64 terms"},
		{"paren depth", parens(16), parens(17), "position 17: nesting deeper than 16"},
		{"negation depth", strings.Repeat("-", 16) + "a", strings.Repeat("-", 17) + "a",
			"position 17: nesting deeper than 16"},
		{"in list", list(100), list(101), "position 510: more than 100 values in list"},
	}
	for _, c := range cases {
		if _, _, err := compileKV(c.ok, traceKVProfile); err != nil {
			t.Errorf("%s at limit: %v", c.name, err)
		}
		if _, _, err := compileKV(c.bad, traceKVProfile); err == nil || err.Error() != c.err {
			t.Errorf("%s over limit: got %v want %s", c.name, err, c.err)
		}
	}
	// Siblings do not accumulate depth.
	if _, _, err := compileKV(strings.Repeat("(-a) ", 20), traceKVProfile); err != nil {
		t.Errorf("sibling groups: %v", err)
	}
}

func TestKVGroupExpr(t *testing.T) {
	ok := []struct {
		key, expr string
		args      []any
	}{
		{"service", "ServiceName", nil},
		{"Resource", "SpanName", nil},
		{"status", "StatusCode", nil},
		{"kind", "SpanKind", nil},
		{"env", kvEnvSQL, kvArgs("deployment.environment.name", "deployment.environment.name", "deployment.environment")},
		{"version", "ResourceAttributes[?]", kvArgs("service.version")},
		{"@service", kvAttr, kvArgs("service")},
		{"http.route", kvAttr, kvArgs("http.route")},
		{"@http.url", kvAliased, kvArgs("http.url", "http.url", "url.full")},
	}
	for _, c := range ok {
		expr, args, err := kvGroupExpr(c.key, traceKVProfile)
		if err != nil || expr != c.expr || (len(args)+len(c.args) > 0 && !reflect.DeepEqual(args, c.args)) {
			t.Errorf("%q: got %q %#v %v", c.key, expr, args, err)
		}
	}
	for _, key := range []string{"duration", "Duration", "trace_id", "span_id", "parent_id", "", "@", "a b", "x'y"} {
		if expr, _, err := kvGroupExpr(key, traceKVProfile); err == nil {
			t.Errorf("%q: want error, got %q", key, expr)
		}
	}
	// A caller appending to the returned args must not corrupt the shared profile.
	_, args, _ := kvGroupExpr("env", traceKVProfile)
	args[0] = "changed"
	if _, again, _ := kvGroupExpr("env", traceKVProfile); again[0] != "deployment.environment.name" {
		t.Error("kvGroupExpr leaks the profile's FieldArgs slice")
	}
}

func TestKVTerm(t *testing.T) {
	cases := []struct {
		key, value string
		negate     bool
		want       string
	}{
		{"service", "api", false, "service:api"},
		{"service", "api", true, "-service:api"},
		{"@http.url", "https://x/y", false, "@http.url:https://x/y"},
		{"service", "", false, `service:""`},
		{"resource", "GET /x", false, `resource:"GET /x"`},
		{"service", "a\u00a0b", false, "service:\"a\u00a0b\""},
		{"service", "a(b", false, `service:"a(b"`},
		{"service", "a)b", false, `service:"a)b"`},
		{"service", `a"b`, false, `service:"a\"b"`},
		{"service", `a\b`, false, `service:"a\\b"`},
		{"service", "*", false, `service:"*"`},
		{"service", "-x", false, `service:"-x"`},
		{"service", ">5", false, `service:">5"`},
		{"service", "<5", false, `service:"<5"`},
		{"service", "[1", false, `service:"[1"`},
		{"service", "OR", false, `service:"OR"`},
		{"service", "AND", false, `service:"AND"`},
		{"service", "NOT", false, `service:"NOT"`},
		{"service", "TO", false, `service:"TO"`},
		// a key the grammar cannot express yields no term, never a free-text search
		{"a b", "x", false, ""},
		{"", "x", false, ""},
		{"-k", "x", false, ""},
	}
	for _, c := range cases {
		got := kvTerm(c.key, c.value, c.negate)
		if got != c.want {
			t.Errorf("kvTerm(%q,%q,%v) = %q want %q", c.key, c.value, c.negate, got, c.want)
		}
		if got == "" || c.negate || c.key != "service" {
			continue
		}
		sql, args, err := compileKV(got, traceKVProfile)
		if err != nil || sql != "(ServiceName = ?)" || !reflect.DeepEqual(args, kvArgs(c.value)) {
			t.Errorf("round trip %q: %q %#v %v", got, sql, args, err)
		}
	}
}

func TestKVAppend(t *testing.T) {
	cases := []struct {
		q, term, want string
		ok            bool
	}{
		{"", "service:x", "service:x", true},
		{"  ", "service:x", "service:x", true},
		{"status:error OR kind:server", "service:x", "(status:error OR kind:server) service:x", true},
		{strings.Repeat("a", 2040), "service:x", "", false},
		{strings.Repeat("(", 16) + "a" + strings.Repeat(")", 16), "service:x", "", false},
		// wrapping must not turn a broken q into a valid query that widens the result
		{"a) OR (b", "service:x", "", false},
		{"a", "", "", false},
	}
	for _, c := range cases {
		got, ok := kvAppend(c.q, c.term, traceKVProfile)
		if ok != c.ok || (c.ok && got != c.want) {
			t.Errorf("kvAppend(%q,%q) = %q,%v want %q,%v", c.q, c.term, got, ok, c.want, c.ok)
		}
	}
	q, _ := kvAppend("status:error OR kind:server", "service:x", traceKVProfile)
	sql, _, err := compileKV(q, traceKVProfile)
	if want := "(((StatusCode = ?) OR (SpanKind = ?)) AND (ServiceName = ?))"; err != nil || sql != want {
		t.Errorf("appended term must narrow: %q %v", sql, err)
	}
}
