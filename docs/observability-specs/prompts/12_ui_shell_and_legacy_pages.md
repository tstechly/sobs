# Prompt 12 — UI shell, theme and legacy list pages

Two PRs. Copy the **Common** block plus **exactly one** PR block into a fresh coding-agent
session at the repo root. Order: PR 1 (the R4 re-capture), then PR 2.

---

## Common (copy with every PR block)

You are implementing part of `docs/observability-specs/specs/12_ui_shell_and_legacy_pages.md` in
the SOBS repo (Go server in `go/cmd/sobs`, embedded chDB, Jinja-subset templates in repo-root
`templates/`, static assets in `static/`). Read the spec first, then
`docs/observability-specs/specs/11_ui_kit_and_explorer_layout.md` §2 (the kit you build on). The
spec is the source of truth. This prompt only adds how to work.

**Precondition:** spec 11 PR 1 is on main (`ls static/sobs-ui.css static/sobs-ui.js
templates/_ui_macros.html`). If not, stop and say so.

**Hard constraints:**
- **No handler, SQL or JSON change in PR 1.** It is templates, CSS and static JS only. If a
  change seems to need Go, it isn't in this PR.
- **Keep every hook.** Don't rename or drop any `id`, `name`, `data-drp-*`, `hx-*` attribute
  or `url_for` target; page JS and the e2e suite bind to them. Tags carrying
  `data-ai-action-*` (`grep -n "data-ai-action-id" templates/base.html templates/logs.html
  templates/traces.html`) may be moved but their opening tag must stay byte-identical: the
  captured AI action manifest (`/api/ai/helper/actions/manifest`) is parsed from those tags'
  attributes and must not change.
- **Nav.** Same 15 links, same `active` conditions. Two items are conditional
  (`query_enabled`, `kubernetes_enabled`); the grouping in spec §2.1 never leaves a label
  without an item. Check the compact sidebar and hamburger mode.
- **Both themes.** The theme follows the OS by default. Every visual change is checked in light
  and dark; put both screenshots in the PR.
- **Jinja subset, no new dependency,** no edit to Bootstrap's own files, and don't move the
  existing inline `<style>` out of `base.html`.
- **Coverage floor** `go/COVERAGE_FLOOR` (85.0 %) must still pass.

**Verification (every PR), from `go/` unless noted:**
- `gofmt -l ./cmd/sobs` prints nothing; `go vet ./... && go test ./...` passes
- repo root: `npm run test:ui` and `npx playwright test`
- replay: `CHDB_LIB_PATH=… go test -tags chdb -run TestGoldenCorpus ./goldenreplay/...`
  (PR 1: after the re-capture; PR 2: without one)
- no local libchdb: use the `Dockerfile.capture` image (see its header and `go/CHDB_PIN.md`) or
  CI. Never hand-edit `golden.tar.gz`. If you can't re-capture, say so plainly, list what needs
  it, and leave the PR as a draft.

---

## PR 1 — shell, theme, legacy rows (re-capture R4)

**Before you start:** check that no other re-capture PR is open (`gh pr list --search
"golden.tar.gz in:title,body"` and ask if unsure). Only one may be open at a time
(`04_IMPLEMENTATION_ROADMAP.md` §4). If R3 is open, wait for it or agree who rebases.

**Goal:** spec §1–§3 and §5.

**Steps:**
1. **Look first.** Start the app with some data and open `/logs`, `/traces`, `/rum`, `/ai` and
   a dashboard in light and dark. Screenshot them as "before". The gap list
   (`05_UI_LOOK_AND_FEEL.md`) was written from templates and old screenshots without a
   browser: confirm each row you are about to fix (especially #6, the two-line timestamp) and
   note in the PR any row that turned out not to be a problem.
2. Record the HTML case list: from `go/testdata/manifest.json`, the cases whose captured
   response is an HTML page. Keep the count for the PR description.
3. `base.html`: kit `<link>` after `bootstrap.min.css`, kit `<script>` with the other static
   scripts; remove `ui_assets()` calls and the macro. `SOBS.echartsTheme()` returns the
   registered `sobs` / `sobs-dark` names.
4. Theme block in `static/sobs-ui.css` (spec §1). Remember `.btn-primary`'s own `--bs-btn-*`
   variables.
5. Nav section labels (spec §2.1). Header macro stops emitting `icon_text_class` (spec §2.2);
   don't edit the 37 callers.
6. Stat-card numbers in `summary.html`, `ai.html` and `rum.html` (spec §2.3).
7. Chart theme: register the two themes in the kit, replace the theme argument at the
   remaining `echarts.init` call sites (spec §2.4). Connect only the time-series charts on
   `/metrics/anomaly` and `/rum`. Run `e2e/chart-reinit.spec.ts`.
8. `logs.html` and `traces.html` rows (spec §3.1). **Mirror the row markup in the live-mode
   JS** (`logs.html`, the function that builds a `<tr>` for a streamed event). Leave the
   `.badge-level-*` CSS: the statistics chips use it.
9. Empty-state links and the relative-time pill (spec §3.2, §3.3), in
   `static/date-range-picker.js` behind the new `data-drp-preset` / label behaviour. Move the
   Live toggle next to the pill without changing its attributes.
10. Update the Go template tests that assert replaced markup; add the new assertions from
    spec §6.
11. Re-capture, then replay. Run the stripped-body check from spec §5 and paste the script and
    its output into the PR description. Any changed JSON, `/static/`, `/v1/` or `/mcp` case is
    an unintended edit: find and revert it.
12. Re-shoot or delete the stale `static/help/*.png`.

**Done when:** spec acceptance items 1–4 and 6 hold. The PR description has: before/after
screenshots (light and dark; full, compact and hamburger sidebar), the HTML case count before
and the changed-case count after (they must match), the stripped-body check, the rows from
`05_UI_LOOK_AND_FEEL.md` you confirmed or dropped in step 1, and test commands with results.

## PR 2 — command palette

**Precondition:** PR 1 merged.

**Goal:** spec §4. No template is edited: `git diff --stat main -- templates/` prints nothing.

**Steps:**
1. Pure function first: `filterItems(items, q)` in `static/sobs-ui.js` with a case in
   `scripts/test-sobs-ui.js` (substring, case-insensitive, pages before other groups).
2. Palette UI in the kit: modal built with DOM APIs on first open, Cmd/Ctrl+K and Esc, arrow
   keys and Enter, `role="listbox"`. Pages come from `.sidebar a.nav-link`.
3. `handleUIPalette` at `GET /api/ui/palette` (route next to the other `/api/` routes in
   `server.go`; confirm `grep -c '"/api/ui/palette' go/testdata/manifest.json` prints `0`).
   Follow the auth and method-guard pattern of a neighbouring read-only `/api/` handler. Every
   value is a `?` arg; URLs are built in Go. On a chDB error return `{"items":[]}` with 200.
4. FakeDB table tests (spec §6) and one Playwright case.

**Done when:** spec acceptance item 5 holds and the replay passes with no re-capture.
