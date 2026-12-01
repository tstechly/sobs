package main

// Lexer and recursive-descent parser for the key:value language (spec 05 §2.1).

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// --- AST and parser ---------------------------------------------------------------

type kvOp int

const (
	kvOpAnd   kvOp = iota // kids
	kvOpOr                // kids
	kvOpNot               // kids[0]
	kvOpText              // vals[0]
	kvOpEq                // key, vals[0]; an unquoted * means "exists"
	kvOpIn                // key, vals
	kvOpCmp               // key, cmp, vals[0]
	kvOpRange             // key, vals[0..1]
)

type kvAtom struct {
	text   string
	quoted bool
	pos    int // byte offset
}

func (a kvAtom) wildcard() bool { return !a.quoted && strings.Contains(a.text, "*") }

type kvExpr struct {
	op     kvOp
	kids   []*kvExpr
	key    string // as typed, including a leading @
	cmp    string // > >= < <=
	vals   []kvAtom
	valPos int // byte offset where the value starts
}

func kvErrf(offset int, format string, a ...any) error {
	return fmt.Errorf("position %d: "+format, append([]any{offset + 1}, a...)...)
}

type kvParser struct {
	s     string
	i     int
	terms int
	depth int
}

// kvSpace reports the byte length of the whitespace rune at the start of s, or 0.
func kvSpace(s string) int {
	if r, n := utf8.DecodeRuneInString(s); unicode.IsSpace(r) {
		return n
	}
	return 0
}

func (p *kvParser) skipSpace() {
	for n := kvSpace(p.s[p.i:]); n > 0; n = kvSpace(p.s[p.i:]) {
		p.i += n
	}
}

func (p *kvParser) at(c byte) bool { return p.i < len(p.s) && p.s[p.i] == c }

// peekOp reports whether the next token is the upper-case operator op.
func (p *kvParser) peekOp(op string) bool {
	rest, ok := strings.CutPrefix(p.s[p.i:], op)
	return ok && (rest == "" || rest[0] == '(' || rest[0] == ')' || kvSpace(rest) > 0)
}

// word reads up to whitespace, ")" or any byte in stop.
func (p *kvParser) word(stop string) kvAtom {
	start := p.i
	for p.i < len(p.s) && !p.at(')') && kvSpace(p.s[p.i:]) == 0 && strings.IndexByte(stop, p.s[p.i]) < 0 {
		p.i++
	}
	return kvAtom{text: p.s[start:p.i], pos: start}
}

// atom reads QUOTED or WORD. A WORD may come back empty.
func (p *kvParser) atom() (kvAtom, error) {
	if !p.at('"') {
		return p.word(""), nil
	}
	start := p.i
	var b strings.Builder
	for p.i++; p.i < len(p.s); p.i++ {
		c := p.s[p.i]
		if c == '"' {
			p.i++
			if p.i < len(p.s) && !p.at(')') && kvSpace(p.s[p.i:]) == 0 {
				return kvAtom{}, kvErrf(p.i, "expected a space or ')' after the closing quote")
			}
			return kvAtom{text: b.String(), quoted: true, pos: start}, nil
		}
		if c == '\\' && p.i+1 < len(p.s) && (p.s[p.i+1] == '"' || p.s[p.i+1] == '\\') {
			p.i++
			c = p.s[p.i]
		}
		b.WriteByte(c)
	}
	return kvAtom{}, kvErrf(start, "unterminated quoted string")
}

// chain parses `next (sep next)*` for OR (explicit) and AND (explicit or juxtaposition).
func (p *kvParser) chain(op kvOp, next func() (*kvExpr, error), more func() bool) (*kvExpr, error) {
	var kids []*kvExpr
	for {
		e, err := next()
		if err != nil {
			return nil, err
		}
		kids = append(kids, e)
		if !more() {
			break
		}
	}
	if len(kids) == 1 {
		return kids[0], nil
	}
	return &kvExpr{op: op, kids: kids}, nil
}

func (p *kvParser) or() (*kvExpr, error) {
	return p.chain(kvOpOr, p.and, func() bool {
		p.skipSpace()
		if p.peekOp("OR") {
			p.i += len("OR")
			return true
		}
		return false
	})
}

func (p *kvParser) and() (*kvExpr, error) {
	return p.chain(kvOpAnd, p.unary, func() bool {
		p.skipSpace()
		if p.peekOp("AND") {
			p.i += len("AND")
			return true
		}
		return p.i < len(p.s) && !p.at(')') && !p.peekOp("OR")
	})
}

// nest guards the recursion for one "(" or negation.
func (p *kvParser) nest(offset int, f func() (*kvExpr, error)) (*kvExpr, error) {
	if p.depth++; p.depth > kvMaxDepth {
		return nil, kvErrf(offset, "nesting deeper than %d", kvMaxDepth)
	}
	defer func() { p.depth-- }()
	return f()
}

func (p *kvParser) unary() (*kvExpr, error) {
	p.skipSpace()
	start := p.i
	switch {
	case p.i >= len(p.s) || p.at(')'):
		return nil, kvErrf(start, "expected a term")
	case p.peekOp("AND"):
		return nil, kvErrf(start, "expected a term before 'AND'")
	case p.peekOp("OR"):
		return nil, kvErrf(start, "expected a term before 'OR'")
	case p.at('-') || p.peekOp("NOT"):
		if p.at('-') {
			p.i++
		} else {
			p.i += len("NOT")
		}
		return p.nest(start, func() (*kvExpr, error) {
			kid, err := p.unary()
			if err != nil {
				return nil, err
			}
			return &kvExpr{op: kvOpNot, kids: []*kvExpr{kid}}, nil
		})
	case p.at('('):
		p.i++
		return p.nest(start, func() (*kvExpr, error) {
			e, err := p.or()
			if err != nil {
				return nil, err
			}
			if !p.at(')') {
				return nil, kvErrf(p.i, "expected ')'")
			}
			p.i++
			return e, nil
		})
	}
	return p.term()
}

func kvKeyByte(c byte) bool {
	return c == '_' || c == '.' || c == '-' || c == '/' ||
		(c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

// kvKeyLen returns the length of the `@?KEYCHARS` prefix of s, or 0 when there is none.
func kvKeyLen(s string) int {
	start := 0
	if strings.HasPrefix(s, "@") {
		start = 1
	}
	i := start
	for i < len(s) && kvKeyByte(s[i]) {
		i++
	}
	if i == start {
		return 0
	}
	return i
}

func (p *kvParser) term() (*kvExpr, error) {
	if p.terms++; p.terms > kvMaxTerms {
		return nil, kvErrf(p.i, "more than %d terms", kvMaxTerms)
	}
	n := kvKeyLen(p.s[p.i:])
	if n == 0 || p.i+n >= len(p.s) || p.s[p.i+n] != ':' {
		a, err := p.atom()
		if err != nil {
			return nil, err
		}
		return &kvExpr{op: kvOpText, vals: []kvAtom{a}}, nil
	}
	e := &kvExpr{key: p.s[p.i : p.i+n]}
	p.i += n + 1
	e.valPos = p.i
	switch {
	case p.at('('):
		return e, p.list(e)
	case p.at('['):
		return e, p.numRange(e)
	case p.at('>') || p.at('<'):
		e.op, e.cmp = kvOpCmp, p.s[p.i:p.i+1]
		p.i++
		if p.at('=') {
			e.cmp += "="
			p.i++
		}
		a := p.word("")
		if a.text == "" {
			return nil, kvErrf(a.pos, "expected a value after '%s'", e.cmp)
		}
		e.vals = []kvAtom{a}
		return e, nil
	}
	a, err := p.atom()
	if err != nil {
		return nil, err
	}
	if a.text == "" && !a.quoted {
		return nil, kvErrf(a.pos, "expected a value after '%s:'", e.key)
	}
	e.op, e.vals = kvOpEq, []kvAtom{a}
	return e, nil
}

// list parses "(" value_atom ( "OR" value_atom )* ")".
func (p *kvParser) list(e *kvExpr) error {
	e.op = kvOpIn
	p.i++
	for {
		p.skipSpace()
		if p.peekOp("OR") {
			return kvErrf(p.i, "expected a value in list")
		}
		a, err := p.atom()
		if err != nil {
			return err
		}
		if a.text == "" && !a.quoted {
			return kvErrf(a.pos, "expected a value in list")
		}
		if len(e.vals) == kvMaxList {
			return kvErrf(a.pos, "more than %d values in list", kvMaxList)
		}
		e.vals = append(e.vals, a)
		p.skipSpace()
		if p.at(')') {
			p.i++
			return nil
		}
		if !p.peekOp("OR") {
			return kvErrf(p.i, "expected 'OR' or ')' in list")
		}
		p.i += len("OR")
	}
}

// numRange parses "[" NUMBER "TO" NUMBER "]". The numbers are validated by the emitter,
// because what counts as a number depends on the field.
func (p *kvParser) numRange(e *kvExpr) error {
	e.op = kvOpRange
	p.i++
	bound := func() error {
		p.skipSpace()
		a := p.word("]")
		if a.text == "" {
			return kvErrf(a.pos, "expected a value in range")
		}
		e.vals = append(e.vals, a)
		p.skipSpace()
		return nil
	}
	if err := bound(); err != nil {
		return err
	}
	if to := p.word("]"); to.text != "TO" {
		return kvErrf(to.pos, "expected 'TO' in range")
	}
	if err := bound(); err != nil {
		return err
	}
	if !p.at(']') {
		return kvErrf(p.i, "expected ']' to close the range")
	}
	p.i++
	return nil
}

// parseKV parses q into an AST. A blank q gives nil, nil. Field-dependent checks (enum values,
// numbers, durations) happen in the emitter, which knows the profile.
func parseKV(q string) (*kvExpr, error) {
	if len(q) > kvMaxBytes {
		return nil, kvErrf(kvMaxBytes, "query is longer than %d bytes", kvMaxBytes)
	}
	p := &kvParser{s: q}
	if p.skipSpace(); p.i == len(q) {
		return nil, nil
	}
	e, err := p.or()
	if err != nil {
		return nil, err
	}
	if p.i < len(q) {
		return nil, kvErrf(p.i, "unmatched ')'")
	}
	return e, nil
}
