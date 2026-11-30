package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sobs/sobs/internal/store/storetest"
)

// No page imports _ui_macros.html yet, so render each macro through the real engine.
//
// Caller contract:
//   - Lists are []any of map[string]any (links: label, url, active; hidden: name, value). The
//     engine renders a typed Go slice as one blank item and can't read struct fields.
//   - An omitted macro param is "", and looping over "" runs once, so loops are guarded.
//   - Call ui_assets() on the first line of the content block, not in <head>.
//   - "Custom range" unhides the closest [hidden] element around the From and To inputs.
//   - query_bar: one per page (fixed error id); the page renders the <datalist>.
//   - empty_state: the caller passes at most two links.
func TestUIMacros(t *testing.T) {
	src, err := os.ReadFile("../../../templates/_ui_macros.html")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name string, body []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("_ui_macros.html", src)
	s := &server{cfg: config{TemplateDir: dir, BasePath: "/sobs"}, db: &storetest.FakeDB{}}

	render := func(call string, ctx map[string]any) string {
		t.Helper()
		write("page.html", []byte(
			`{% from "_ui_macros.html" import ui_assets, time_pill, query_bar, empty_state %}{{ `+call+` }}`))
		out, err := s.newEngine(httptest.NewRequest("GET", "/", nil)).Render("page.html", ctx)
		if err != nil {
			t.Fatalf("%s: %v", call, err)
		}
		return out
	}
	check := func(out string, want, absent []string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(out, w) {
				t.Errorf("missing %q in:\n%s", w, out)
			}
		}
		for _, a := range absent {
			if strings.Contains(out, a) {
				t.Errorf("unexpected %q in:\n%s", a, out)
			}
		}
	}
	const hostile = `"><script>x()</script>`
	link := func(label, url string, active bool) map[string]any {
		return map[string]any{"label": label, "url": url, "active": active}
	}

	check(render(`ui_assets()`, nil), []string{
		`<link rel="stylesheet" href="/sobs/static/sobs-ui.css">`,
		`<script src="/sobs/static/sobs-ui.js"></script>`,
	}, nil)

	pill := render(`time_pill(label, links, 'from-ts', 'to-ts')`, map[string]any{
		"label": hostile,
		"links": []any{link("Past 1 hour", "/x?a=1&range=1h", true), link(hostile, "/x?range=4h", false)},
	})
	check(pill, []string{
		`class="sobs-pill dropdown-toggle" data-bs-toggle="dropdown"`,
		`<a class="dropdown-item active" href="/x?a=1&amp;range=1h" aria-current="true">Past 1 hour</a>`,
		`<a class="dropdown-item" href="/x?range=4h">&#34;&gt;&lt;script&gt;`,
		`data-sobs-custom-from="from-ts" data-sobs-custom-to="to-ts">Custom range</button>`,
	}, []string{"<script>", " btn "})
	if n := strings.Count(pill, `aria-current`); n != 1 {
		t.Errorf("aria-current count = %d, want 1", n)
	}
	real := render(`time_pill('Past 1 hour', links)`, map[string]any{
		"links": windowLinkItems(windowLinks(httptest.NewRequest("GET", "/x?q=a", nil), "1h")),
	})
	check(real, []string{
		`<a class="dropdown-item active" href="?q=a&amp;range=1h" aria-current="true">Past 1 hour</a>`,
		`<a class="dropdown-item" href="?q=a&amp;range=7d">Past 7 days</a>`,
	}, nil)
	if a, n := strings.Count(real, "<a "), strings.Count(real, "aria-current"); a != 5 || n != 1 {
		t.Errorf("real links: %d anchors, %d aria-current; want 5 and 1", a, n)
	}
	check(render(`time_pill('Past 1 hour', none)`, nil),
		[]string{"Past 1 hour"}, []string{"<a ", "Custom range"})

	check(render(`query_bar(q, error, 'q-keys', hidden)`, map[string]any{
		"q": hostile, "error": hostile,
		"hidden": []any{map[string]any{"name": "range", "value": hostile}},
	}), []string{
		`<form method="get" class="sobs-qbar mb-2" role="search">`,
		`<input type="hidden" name="range" value="&#34;&gt;&lt;script&gt;`,
		`<input type="search" name="q" value="&#34;&gt;&lt;script&gt;`,
		`list="q-keys"`, `aria-invalid="true"`, `role="alert">&#34;&gt;`, `aria-label="Search"`,
	}, []string{"<script>"})
	check(render(`query_bar()`, nil), []string{`type="search" name="q" value=""`},
		[]string{`type="hidden"`, "list=", `role="alert"`, "aria-invalid"})

	check(render(`empty_state(title, links)`, map[string]any{
		"title": hostile,
		"links": []any{link("Search the last 24 hours", "/x?q=a&range=24h", false), link("Clear the query", "/x", false)},
	}), []string{
		`href="/x?q=a&amp;range=24h">Search the last 24 hours</a>`, `href="/x">Clear the query</a>`,
		`&lt;script&gt;`,
	}, []string{"<script>"})
	check(render(`empty_state('No logs match')`, nil), []string{"No logs match"}, []string{"<a "})
}
