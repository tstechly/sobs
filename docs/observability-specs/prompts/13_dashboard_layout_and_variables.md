# Prompt 13 — Dashboard layout and variables

Two PR blocks. Copy the **Common** block plus one PR block into a fresh coding-agent session at
the repo root. Both change the same captured template, so if both are ready, do them in one
session and one re-capture.

---

## Common (copy with every PR block)

You are implementing part of `docs/observability-specs/specs/13_dashboard_layout_and_variables.md`
in the SOBS repo (Go server in `go/cmd/sobs`, embedded chDB, Jinja-subset templates in repo-root
`templates/`). Read the spec first. It is the source of truth. This prompt only adds how to
work.

**Hard constraints:**
- **Golden corpus.** `templates/custom_dashboard_view.html` is captured, so this needs a
  re-capture. Only one re-capture PR may be open at a time
  (`docs/observability-specs/04_IMPLEMENTATION_ROADMAP.md` §4): ride R4 (spec 12 PR 1) or a
  later one, or wait. The changed set must be the `/dashboards/…` HTML cases only. The
  `/api/dashboards/spec/compile`, `/api/dashboards/spec/render` and `/api/dashboards/render`
  cases must **not** change.
- **No DDL.** `width` goes into the existing `OptionsJson`. Absent means `half`, today's layout.
- **Keep every hook** in the card header: `id`, `data-chart-id`, `data-edit-url`,
  `data-clone-url`, form actions. `templates/custom_dashboard_view.html.bak` is a stray backup:
  don't edit it, don't delete it in this PR.
- **SQL safety.** Variable values are `?` args added by `compileBuilderSQL`. Never substitute a
  variable into a user's raw SQL text. With no variable set, the compiled SQL is byte-identical
  to today's.
- Jinja subset only, no new dependency, coverage floor `go/COVERAGE_FLOOR` (85.0 %).

**Verification, from `go/`:** `gofmt -l ./cmd/sobs`; `go vet ./... && go test ./...`; the chdb
execution test from spec 00 (`-tags chdb`, `./cmd/sobs/`); re-capture and `TestGoldenCorpus`
(no local libchdb: `Dockerfile.capture` or CI; never hand-edit `golden.tar.gz`).

**PR description lists:** changed captures (expected: the dashboard view case, plus any other
`/dashboards/…` case whose response re-renders that template; the replay diff decides),
proof that the compile/render cases didn't change, test commands with results, screenshots
(light, dark, narrow; hover and keyboard focus on a card).

---

## PR 1 — hover actions and widget width

**Precondition:** spec 12 PR 1 on main or in the same PR (`grep -n "sobs-ui.css"
templates/base.html` prints a line). Without it this page doesn't load the kit CSS and
`.sobs-hover-actions` does nothing.

**Steps:**
1. Wrap the card header buttons in `.sobs-hover-actions` (spec §1). Check focus-within with the
   keyboard and that touch (`@media (hover: none)`) shows them.
2. `width` in `OptionsJson`: parse with a default, write from the chart editor's new "Width"
   select (find the handler behind `url_for('edit_chart', …)`), validate in Go.
3. Column class from `width` in the template.
4. Tests: parsing table, export → import keeps `width` (spec §5).

## PR 2 — variables bar

**Precondition:** spec 10 PR 1 on main (`grep -n "func svcTagScope" go/cmd/sobs/svctag_sql.go`).
If `templates/_svctag_scope.html` doesn't exist yet, create it as prompt 10 PR 2 step 1
describes (create-or-reuse, roadmap §3).

**Steps:**
1. Read `compileBuilderSQL` (`chart_builder_sql.go`) and how the dashboard view renders charts.
2. `env` and `service` in the dashboard URL; pass them to the builder as an optional scope.
   Unit-test: set → one more `?` and arg per variable; unset → SQL equals the current golden
   text.
3. Variables bar under the title. Raw-SQL charts get the "not scoped" hint when a variable is
   set.
4. Extend the chdb execution test with one scoped chart per builder source.

**Done when:** the spec's four acceptance items hold.
