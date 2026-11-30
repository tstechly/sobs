package main

// Fuzz targets for the key:value compiler (spec 05 §7.2). The seeds run on every plain
// `go test`.

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

// The \xc2 pairs are the UTF-8 bytes of the NBSP and NEL space runes.
var kvNastySeeds = []string{
	"", "'", `"`, "`", `\`, `\"`, "?", "(", ")", "a) OR (b", ";", "--", "/*", ":", "OR", "AND",
	"NOT", "TO", "-x", "*", "a*b", "%_", ">5", "<=5", "[1 TO 2]", "a b", "a\xc2\xa0b",
	"a\xc2\x85b", "a\x00b", "\xff", "🚀", strings.Repeat("(", 3*1024),
}

func kvSeeds() []string {
	seeds := append([]string{}, kvNastySeeds...)
	for _, c := range kvCompileCases {
		seeds = append(seeds, c.in)
	}
	for _, c := range kvErrorCases {
		seeds = append(seeds, c.in)
	}
	return seeds
}

// kvOuterPair reports whether the parentheses balance and the first "(" closes only at the
// last byte, so "(a) OR (b)" does not pass.
func kvOuterPair(sql string) bool {
	if !strings.HasPrefix(sql, "(") {
		return false
	}
	depth := 0
	for i := 0; i < len(sql); i++ {
		switch sql[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i == len(sql)-1
			}
		}
	}
	return false
}

// FuzzCompileKV checks that compileKV never panics and keeps the spec 05 §2.4 contract.
func FuzzCompileKV(f *testing.F) {
	for _, s := range kvSeeds() {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, q string) {
		sql, args, err := compileKV(q, traceKVProfile)
		if err != nil || sql == "" {
			if sql != "" || args != nil {
				t.Fatalf("%q: sql %q args %#v err %v", q, sql, args, err)
			}
			return
		}
		for _, bad := range []string{"'", `"`, "`", ";", "--", "/*"} {
			if strings.Contains(sql, bad) {
				t.Fatalf("%q: sql contains %q: %s", q, bad, sql)
			}
		}
		if n := strings.Count(sql, "?"); n != len(args) {
			t.Fatalf("%q: %d placeholders, %d args: %s", q, n, len(args), sql)
		}
		if !kvOuterPair(sql) {
			t.Fatalf("%q: not wrapped in one balanced pair: %s", q, sql)
		}
	})
}

// FuzzKVTermRoundTrip checks that kvTerm output compiles back to equality with the exact value.
func FuzzKVTermRoundTrip(f *testing.F) {
	for _, s := range kvSeeds() {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, v string) {
		// The negated attribute term is the longest of the four.
		if !utf8.ValidString(v) || len(kvTerm("@k", v, true)) > kvMaxBytes {
			t.Skip()
		}
		cases := []struct {
			key    string
			negate bool
			sql    string
			args   []any
		}{
			{"service", false, "(ServiceName = ?)", []any{v}},
			{"service", true, "(NOT (ServiceName = ?))", []any{v}},
			{"@k", false, "(SpanAttributes[?] = ?)", []any{"k", v}},
			{"@k", true, "(NOT (SpanAttributes[?] = ?))", []any{"k", v}},
		}
		for _, c := range cases {
			term := kvTerm(c.key, v, c.negate)
			sql, args, err := compileKV(term, traceKVProfile)
			if err != nil || sql != c.sql || !reflect.DeepEqual(args, c.args) {
				t.Fatalf("value %q, term %q: sql %q args %#v err %v", v, term, sql, args, err)
			}
		}
	})
}
