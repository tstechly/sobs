# Spec 13 — Dashboard layout and variables

Covers [05_UI_LOOK_AND_FEEL.md](../05_UI_LOOK_AND_FEEL.md) rows **#18** and **#19**. Priority
**P2**. Effort S + M. Prompt:
[prompts/13_dashboard_layout_and_variables.md](../prompts/13_dashboard_layout_and_variables.md).

Dashboards are outside the README's core scope (APM, logs, metrics). This spec exists because
05 lists the two rows; build it only after specs 11 and 12.

## 0. Shape of the change

| PR | Content | Golden re-capture | Needs |
|---|---|---|---|
| **PR 1** | Hover-only widget actions; per-widget width (half/full) stored in `OptionsJson` | **Yes.** `custom_dashboard_view.html` is captured (`/dashboards/d0000000-…-d001`). Ride R4 or a later re-capture, don't open a new one | **12 PR 1**: this captured page loads the kit CSS only once `base.html` links it, so `.sobs-hover-actions` has no effect before R4 |
| **PR 2** | Variables bar: `env` and `service` selectors that scope builder charts | **Yes**, same template. Ship with PR 1 in one re-capture when both are ready | 10 PR 1 (`svctag_sql.go`) |

Zero DDL: `sobs_chart_configs.OptionsJson` (`schema.sql:102`) already stores per-chart options.

## 1. Widget actions on hover (PR 1)

The card header's action buttons (edit, clone, export, delete; `custom_dashboard_view.html:166-200`)
get wrapped in `.sobs-hover-actions` (spec 11 §2.2): hidden until the card is hovered or has
focus within, always visible on touch devices. Keep every `id`, `data-chart-id`, `data-*-url`
and form action unchanged; the page's JS binds to them. The anomaly badge stays visible.

## 2. Per-widget width (PR 1)

- `OptionsJson` gains `"width": "half" | "full"` (default `half` when absent, which is today's
  layout, so existing dashboards don't move).
- The card's column class becomes `col-lg-6` or `col-12` (`custom_dashboard_view.html:162`).
- The chart editor gets a "Width" select. Find the existing edit handler by its `url_for` name
  `edit_chart`; validate against the two values in Go (unknown → `half`).
- Charts already resize with their container. If one doesn't after a width change, call
  `resize()` once on load.
- Export/import (`handlers_forms.go`, the `options_json` round trip) carries the key for free
  because it copies `OptionsJson` whole. Assert that in a test.

ponytail: two widths, no drag/resize grid. A 12-column drag layout is effort L (pointer
handling, collision, a layout store, touch) for a single-user tool. Add it when someone asks to
put three charts in a row.

## 3. Variables bar (PR 2)

- Under the dashboard title: spec 10's `templates/_svctag_scope.html` partial (`env`), plus a
  `service` select fed by `SELECT DISTINCT ServiceName` over the dashboard's window (≤ 200).
  Selections live in the URL (`?env=&service=`), like every other filter in SOBS.
- Scope applies to **builder charts only** (`compileBuilderSQL`): when a variable is set, add
  `AND ServiceName = ?` and/or spec 10's `svcTagScope` condition to the builder's WHERE, as
  `?` args. Sources without those columns ignore the variable.
- Raw-SQL charts are not rewritten. They show a small "not scoped" hint in the card header when
  a variable is set. ponytail: no `$service` text substitution into user SQL; that is string
  templating into SQL and needs its own escaping design. Add named parameters if users ask.
- No variable set → the compiled SQL is byte-identical to today's (the captured
  `/api/dashboards/spec/compile` and `/api/dashboards/render` cases must not change).

## 4. Golden corpus

- Expected changed captures: the dashboard view case (`/dashboards/d0000000-…-d001`) and any
  other `/dashboards/…` case whose response re-renders `custom_dashboard_view.html` (the chart
  edit/clone cases are POSTs; check what they return). List them with
  `grep -n '"path": "/dashboards' go/testdata/manifest.json` and let the replay diff confirm.
- Must not change: `/api/dashboards/spec/compile`, `/api/dashboards/spec/render`,
  `/api/dashboards/render` cases (no variable is sent in any of them).

## 5. Tests

- Go: width parsing (absent, `half`, `full`, garbage → `half`); export → import keeps `width`;
  builder SQL with `service` set has one more `?` and one more arg, and equals today's SQL when
  unset; raw-SQL chart is untouched and flagged.
- Extend the existing chdb execution test (spec 00) with one scoped builder chart per source.
- Manual: hover and keyboard focus reveal the actions; a `full` chart spans the row; both themes.

## 6. Acceptance

1. Widget buttons appear on hover/focus and are always visible on touch.
2. A chart set to "full" spans the row; existing dashboards look the same as before.
3. Choosing a service in the variables bar changes builder charts and flags raw-SQL charts.
4. With no variable set, compile/render captures are unchanged.
