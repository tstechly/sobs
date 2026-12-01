package main

// The `key:value` search language (spec 05 §2): parseKV builds an AST, compileKV turns it into
// a ClickHouse condition. Output contract (spec 05 §2.4): the SQL never contains a quote
// character, because store.inlineParams skips `?` inside quoted literals. Every user string,
// attribute keys included, is a `?` arg, appended in the same order as its `?` in the text.

import (
	"errors"
	"fmt"
	"maps"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

const (
	kvMaxBytes = 2048
	kvMaxTerms = 64
	kvMaxDepth = 16
	kvMaxList  = 100
)

type kvKind int

const (
	// Named kvKind* because telemetry.go already has a kvString func.
	kvKindString kvKind = iota
	kvKindEnum
	kvKindID
	kvKindDuration
)

// kvField is a reserved key. Expr is fixed SQL from Go code and may hold `?` whose args are
// FieldArgs (e.g. a map key); it never contains a quote character.
type kvField struct {
	Expr      string
	FieldArgs []any
	Kind      kvKind
	Enum      map[string]string // lower-cased input -> stored value (status, kind)
}

// kvProfile describes one signal.
type kvProfile struct {
	Reserved map[string]kvField // lower-cased key (aliases listed separately) -> field
	AttrMap  string             // fixed column name
	FreeText []string           // fixed column names searched by bare words
}

var traceKVProfile = func() kvProfile {
	envExpr, envArgs := svcTagEnvExpr("ResourceAttributes")
	verExpr, verArgs := svcTagVersionExpr("ResourceAttributes")
	name := kvField{Expr: "SpanName"}
	return kvProfile{
		Reserved: map[string]kvField{
			"service":  {Expr: "ServiceName"},
			"resource": name, "resource_name": name, "name": name, "operation": name,
			"status": {Expr: "StatusCode", Kind: kvKindEnum, Enum: map[string]string{
				"error": "STATUS_CODE_ERROR", "ok": "STATUS_CODE_OK", "unset": "STATUS_CODE_UNSET",
			}},
			"kind": {Expr: "SpanKind", Kind: kvKindEnum, Enum: map[string]string{
				"server": "SERVER", "client": "CLIENT", "producer": "PRODUCER",
				"consumer": "CONSUMER", "internal": "INTERNAL",
			}},
			"trace_id":  {Expr: "TraceId", Kind: kvKindID},
			"span_id":   {Expr: "SpanId", Kind: kvKindID},
			"parent_id": {Expr: "ParentSpanId", Kind: kvKindID},
			"env":       {Expr: envExpr, FieldArgs: envArgs},
			"version":   {Expr: verExpr, FieldArgs: verArgs},
			"duration":  {Expr: "Duration", Kind: kvKindDuration},
		},
		AttrMap:  "SpanAttributes",
		FreeText: []string{"SpanName", "StatusMessage"},
	}
}()

// kvSemconvAlias pairs old and new HTTP semconv attribute names, in both directions.
// ponytail: only the three pairs handleViewTraces reads; extend when a user asks.
var kvSemconvAlias = func() map[string]string {
	m := map[string]string{
		"http.method":      "http.request.method",
		"http.url":         "url.full",
		"http.status_code": "http.response.status_code",
	}
	for oldName, newName := range maps.Clone(m) {
		m[newName] = oldName
	}
	return m
}()

var kvDurationUnits = map[string]int64{
	"ns": 1, "us": 1e3, "µs": 1e3, "ms": 1e6, "s": 1e9, "m": 60e9, "h": 3600e9,
}

// --- SQL emitter ------------------------------------------------------------------

type kvEmitter struct {
	profile kvProfile
	args    []any
}

// expr writes a field expression and records its args; call it once per occurrence in the text.
func (m *kvEmitter) expr(f kvField) string {
	m.args = append(m.args, f.FieldArgs...)
	return f.Expr
}

func (m *kvEmitter) bind(v any) string {
	m.args = append(m.args, v)
	return "?"
}

// kvResolve maps a key to its reserved field or, with attr=true, to an attribute lookup.
// `@k` is always an attribute.
func kvResolve(key string, p kvProfile) (f kvField, name string, attr bool) {
	name, explicit := strings.CutPrefix(key, "@")
	if !explicit {
		if f, ok := p.Reserved[strings.ToLower(name)]; ok {
			return f, strings.ToLower(name), false
		}
	}
	if alias, ok := kvSemconvAlias[name]; ok {
		m := p.AttrMap
		return kvField{
			Expr:      "if(mapContains(" + m + ", ?), " + m + "[?], " + m + "[?])",
			FieldArgs: []any{name, name, alias},
		}, name, true
	}
	return kvField{Expr: p.AttrMap + "[?]", FieldArgs: []any{name}}, name, true
}

// sql returns the condition for e without outer parentheses; every caller adds one pair.
func (m *kvEmitter) sql(e *kvExpr) (string, error) {
	switch e.op {
	case kvOpAnd, kvOpOr:
		parts := make([]string, len(e.kids))
		for i, kid := range e.kids {
			s, err := m.sql(kid)
			if err != nil {
				return "", err
			}
			parts[i] = "(" + s + ")"
		}
		if e.op == kvOpOr {
			return strings.Join(parts, " OR "), nil
		}
		return strings.Join(parts, " AND "), nil
	case kvOpNot:
		s, err := m.sql(e.kids[0])
		return "NOT (" + s + ")", err
	case kvOpText:
		word := e.vals[0].text
		if !e.vals[0].quoted {
			word = strings.ReplaceAll(word, "*", "")
		}
		parts := make([]string, len(m.profile.FreeText))
		for i, col := range m.profile.FreeText {
			parts[i] = "positionCaseInsensitiveUTF8(" + col + ", " + m.bind(word) + ") > 0"
		}
		return strings.Join(parts, " OR "), nil
	}

	f, name, attr := kvResolve(e.key, m.profile)
	numericOK := attr || f.Kind == kvKindDuration
	switch e.op {
	case kvOpCmp, kvOpRange:
		if !numericOK {
			return "", kvErrf(e.valPos, "%s does not support comparisons or ranges", name)
		}
		x := m.expr(f)
		if attr {
			x = "toFloat64OrNull(" + x + ")"
		}
		binds := make([]string, len(e.vals))
		for i, a := range e.vals {
			v, err := kvNumeric(a, f.Kind)
			if err != nil {
				return "", err
			}
			binds[i] = m.bind(v)
		}
		cond := x + " " + e.cmp + " " + binds[0]
		if e.op == kvOpRange {
			cond = x + " BETWEEN " + binds[0] + " AND " + binds[1]
		}
		if attr {
			// Without ifNull, NOT would also drop rows where the value is missing.
			cond = "ifNull(" + cond + ", 0)"
		}
		return cond, nil
	}

	if e.op == kvOpEq && !e.vals[0].quoted && e.vals[0].text == "*" {
		switch {
		case attr:
			s := "mapContains(" + m.profile.AttrMap + ", " + m.bind(name) + ")"
			if alias, ok := kvSemconvAlias[name]; ok {
				s += " OR mapContains(" + m.profile.AttrMap + ", " + m.bind(alias) + ")"
			}
			return s, nil
		case f.Kind == kvKindString:
			// A reserved column always exists, so "exists" means non-empty.
			return m.expr(f) + " != " + m.bind(""), nil
		}
	}

	values := make([]any, len(e.vals))
	like := false
	for i, a := range e.vals {
		if a.wildcard() {
			if f.Kind != kvKindString {
				return "", kvErrf(a.pos, "wildcards are not supported for %s", name)
			}
			like = true
		}
		switch f.Kind {
		case kvKindString:
			values[i] = a.text
		case kvKindID:
			values[i] = strings.ToLower(a.text)
		case kvKindEnum:
			stored, ok := f.Enum[strings.ToLower(a.text)]
			if !ok {
				allowed := strings.Join(slices.Sorted(maps.Keys(f.Enum)), ", ")
				return "", kvErrf(a.pos, "invalid %s '%s' (allowed: %s)", name, a.text, allowed)
			}
			values[i] = stored
		case kvKindDuration:
			v, err := kvNumeric(a, f.Kind)
			if err != nil {
				return "", err
			}
			values[i] = v
		}
	}
	if like {
		// One wildcard turns the whole list into LIKEs, so every atom needs escaping.
		parts := make([]string, len(e.vals))
		for i, a := range e.vals {
			parts[i] = m.expr(f) + " LIKE " + m.bind(kvLikePattern(a))
		}
		return strings.Join(parts, " OR "), nil
	}
	x := m.expr(f)
	if e.op == kvOpEq {
		return x + " = " + m.bind(values[0]), nil
	}
	binds := make([]string, len(values))
	for i, v := range values {
		binds[i] = m.bind(v)
	}
	return x + " IN (" + strings.Join(binds, ", ") + ")", nil
}

func kvLikePattern(a kvAtom) string {
	s := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(a.text)
	if !a.quoted {
		s = strings.ReplaceAll(s, "*", "%")
	}
	return s
}

// kvIsNumber accepts -?[0-9]+(\.[0-9]+)? only; strconv alone also takes 1e3, NaN, Inf and 0x10.
func kvIsNumber(s string) bool {
	whole, frac, dot := strings.Cut(strings.TrimPrefix(s, "-"), ".")
	digits := func(d string) bool { return d != "" && strings.Trim(d, "0123456789") == "" }
	return digits(whole) && (!dot || digits(frac))
}

// kvNumeric converts a comparison operand: int64 nanoseconds for durations, else float64.
func kvNumeric(a kvAtom, kind kvKind) (any, error) {
	if kind == kvKindDuration {
		if a.wildcard() {
			return nil, kvErrf(a.pos, "wildcards are not supported for duration")
		}
		ns, err := parseKVDuration(a.text)
		if err != nil {
			return nil, kvErrf(a.pos, "%v", err)
		}
		return ns, nil
	}
	if kvIsNumber(a.text) {
		if v, err := strconv.ParseFloat(a.text, 64); err == nil {
			return v, nil
		}
	}
	return nil, kvErrf(a.pos, "invalid number '%s'", a.text)
}

// parseKVDuration parses NUMBER+unit into nanoseconds with exact arithmetic.
func parseKVDuration(s string) (int64, error) {
	cut := len(s) - len(strings.TrimLeft(s, "-.0123456789"))
	num, unit := s[:cut], s[cut:]
	if !kvIsNumber(num) {
		return 0, fmt.Errorf("invalid duration '%s'", s)
	}
	if unit == "" {
		return 0, fmt.Errorf("add a unit to duration '%s' (ns, us, µs, ms, s, m, h)", s)
	}
	scale, ok := kvDurationUnits[unit]
	r, numOK := new(big.Rat).SetString(num)
	if !ok || !numOK {
		return 0, fmt.Errorf("invalid duration '%s'", s)
	}
	r.Mul(r, new(big.Rat).SetInt64(scale))
	switch {
	case r.Sign() < 0:
		return 0, fmt.Errorf("duration '%s' is negative", s)
	case !r.IsInt():
		return 0, fmt.Errorf("duration '%s' is not a whole number of nanoseconds", s)
	case !r.Num().IsInt64():
		return 0, fmt.Errorf("duration '%s' is too large", s)
	}
	return r.Num().Int64(), nil
}

// --- Public helpers ---------------------------------------------------------------

// compileKV parses q and returns a parenthesized boolean SQL fragment and its args, or "" when
// q is blank. Errors carry a 1-based byte position.
func compileKV(q string, p kvProfile) (string, []any, error) {
	e, err := parseKV(q)
	if err != nil || e == nil {
		return "", nil, err
	}
	m := &kvEmitter{profile: p}
	s, err := m.sql(e)
	if err != nil {
		return "", nil, err
	}
	return "(" + s + ")", m.args, nil
}

// kvGroupExpr returns the SQL expression for a group-by key (reserved or @attr). Duration and
// the id fields are not groupable: one group per span would build a huge hash table.
func kvGroupExpr(key string, p kvProfile) (string, []any, error) {
	if key == "" || kvKeyLen(key) != len(key) {
		return "", nil, errors.New("invalid group-by key")
	}
	f, name, _ := kvResolve(key, p)
	if f.Kind == kvKindDuration || f.Kind == kvKindID {
		return "", nil, fmt.Errorf("cannot group by %s", name)
	}
	return f.Expr, slices.Clone(f.FieldArgs), nil
}

// kvTerm renders key:value as query text that compileKV parses back to exactly `<expr> = ?`
// with arg value. A key the grammar cannot express gives "" (which kvAppend rejects), so it
// never silently turns into a free-text search. For enum keys the caller passes the input
// spelling, not the stored value.
func kvTerm(key, value string, negate bool) string {
	if kvKeyLen(key) != len(key) || key == "" || key[0] == '-' {
		return ""
	}
	quote := value == "" || strings.ContainsAny(value, `()"\*`) ||
		strings.ContainsFunc(value, unicode.IsSpace) || strings.ContainsRune("-<>[", rune(value[0])) ||
		value == "AND" || value == "OR" || value == "NOT" || value == "TO"
	if quote {
		value = `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(value) + `"`
	}
	if negate {
		return "-" + key + ":" + value
	}
	return key + ":" + value
}

// kvAppend ANDs term onto q, parenthesizing q so that a top-level OR still narrows. ok is
// false when q or the result does not compile (e.g. a limit is exceeded); the caller then
// renders the value without a link.
func kvAppend(q, term string, p kvProfile) (string, bool) {
	// q must be valid on its own: wrapping "a) OR (b" would otherwise yield a widening query.
	if _, _, err := compileKV(q, p); err != nil || term == "" {
		return "", false
	}
	out := term
	if strings.TrimSpace(q) != "" {
		out = "(" + q + ") " + term
	}
	if _, _, err := compileKV(out, p); err != nil {
		return "", false
	}
	return out, true
}
