'use strict';

// Node check for static/sobs-ui.js (spec 11 §6). Plain node:assert, stub window/document.
const assert = require('node:assert');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const source = fs.readFileSync(path.join(__dirname, '..', 'static', 'sobs-ui.js'), 'utf8');

function listeners() {
  const calls = [];
  const add = (name, fn) => calls.push({ name, fn });
  return { calls, add };
}

// A row or service label: just enough DOM for init().
function stubElement(attrs) {
  const on = listeners();
  const style = {};
  const events = [];
  return {
    on,
    style: { setProperty: (k, v) => { style[k] = v; } },
    styles: style,
    events,
    getAttribute: (k) => (k in attrs ? attrs[k] : null),
    addEventListener: on.add,
    dispatchEvent: (e) => events.push(e.type),
  };
}

function load({ readyState = 'loading', main = null, href = 'http://x/p' } = {}) {
  const doc = listeners();
  const body = listeners();
  const navigated = [];
  const window = {
    location: { href, assign: (u) => navigated.push(u) },
    getSelection: () => window.selection,
    selection: '',
  };
  const document = {
    readyState,
    addEventListener: doc.add,
    body: { addEventListener: body.add },
    getElementById: (id) => (id === 'mainContent' ? main : null),
  };
  const context = vm.createContext({
    window,
    document,
    URL,
    CustomEvent: class { constructor(type) { this.type = type; } },
  });
  const run = () => vm.runInContext(source, context);
  run();
  return { window, document, ui: window.SOBS.ui, run, doc, body, navigated };
}

function mainWith(bySelector) {
  return { querySelectorAll: (sel) => bySelector[sel] || [] };
}

// svcIndex: pinned vectors from spec 11 §2.3.
{
  const { ui } = load();
  const vectors = { api: 11, checkout: 1, frontend: 9, db: 7, a: 4, 'payment-service': 7 };
  for (const [name, want] of Object.entries(vectors)) {
    assert.strictEqual(ui.svcIndex(name), want, `svcIndex(${name})`);
  }
  assert.strictEqual(ui.svcIndex(''), -1);
  assert.strictEqual(ui.svcIndex(null), -1);
}

// svcColor reads the token through SOBS.cssVar.
{
  const { ui, window } = load();
  window.SOBS.cssVar = (name) => name;
  assert.strictEqual(ui.svcColor('api'), '--sobs-svc-11');
  assert.strictEqual(ui.svcColor(''), '--bs-secondary-color');
}

// Double load keeps one SOBS.ui and registers the listeners once. init() is not run inline.
{
  const label = stubElement({ 'data-svc': 'api' });
  const env = load({ main: mainWith({ '[data-svc]': [label] }) });
  const first = env.window.SOBS.ui;
  const count = () => env.doc.calls.length + env.body.calls.length;
  const before = count();
  env.run();
  assert.strictEqual(env.window.SOBS.ui, first);
  assert.strictEqual(count(), before);
  assert.deepStrictEqual(env.doc.calls.map((c) => c.name), ['DOMContentLoaded']);
  assert.deepStrictEqual(env.body.calls.map((c) => c.name), ['htmx:afterSettle']);
  assert.deepStrictEqual(label.styles, {}, 'init ran before DOMContentLoaded');

  env.doc.calls[0].fn();
  assert.strictEqual(label.styles['--svc'], 'var(--sobs-svc-11)', 'var() so theme switches apply');
}

// With the document already parsed, init() runs at once.
{
  const label = stubElement({ 'data-svc': '' });
  load({ readyState: 'complete', main: mainWith({ '[data-svc]': [label] }) });
  assert.strictEqual(label.styles['--svc'], 'var(--bs-secondary-color)');
}

// A page without #mainContent is tolerated.
load({ readyState: 'complete' });

// Row wiring (spec 11 §4.1): click and Enter/Space activate, once per row.
{
  const row = stubElement({});
  const env = load({ readyState: 'complete', main: mainWith({ '[data-sobs-row]': [row] }) });
  env.ui.init();
  assert.deepStrictEqual(row.on.calls.map((c) => c.name), ['click', 'keydown']);
  const [click, keydown] = row.on.calls.map((c) => c.fn);
  const plain = { closest: () => null };
  let prevented = 0;
  const ev = (extra) => ({ target: plain, preventDefault: () => { prevented++; }, ...extra });

  click(ev());
  keydown(ev({ key: 'Enter' }));
  keydown(ev({ key: ' ' }));
  assert.deepStrictEqual(row.events, ['sobs:row-open', 'sobs:row-open', 'sobs:row-open']);
  assert.strictEqual(prevented, 2, 'Space must not scroll');

  row.events.length = 0;
  keydown(ev({ key: 'Tab' }));
  click(ev({ target: { closest: () => ({}) } })); // started in a link, button, ...
  env.window.selection = 'copied text';
  click(ev());
  assert.deepStrictEqual(row.events, []);
}

// zoomToWindow: set from_ts/to_ts, drop range/offset, keep the rest.
{
  const env = load({ href: 'http://x/p?q=a+b&range=1h&offset=50&from_ts=old' });
  let handler;
  let zoom = { startValue: Date.UTC(2026, 10, 29, 14, 0), endValue: Date.UTC(2026, 10, 29, 15, 10) };
  env.ui.zoomToWindow({
    on: (name, fn) => { assert.strictEqual(name, 'datazoom'); handler = fn; },
    getOption: () => ({ dataZoom: [zoom] }),
  });
  handler();
  const url = new URL(env.navigated[0]);
  assert.deepStrictEqual([...url.searchParams], [
    ['q', 'a b'],
    ['from_ts', '2026-11-29T14:00:00.000Z'],
    ['to_ts', '2026-11-29T15:10:00.000Z'],
  ]);

  // Category-axis indices or an empty selection must not navigate to 1970.
  zoom = { startValue: 0, endValue: 5 };
  handler();
  zoom = {};
  handler();
  assert.strictEqual(env.navigated.length, 1);

  // Toolbox drag-zoom: its dataZoom component is internal, so getOption() omits it and the
  // values only arrive in the event payload.
  env.ui.zoomToWindow({ on: (_n, fn) => { handler = fn; }, getOption: () => ({ dataZoom: [] }) });
  handler({
    type: 'datazoom',
    batch: [{ startValue: Date.UTC(2026, 10, 29, 9, 0), endValue: Date.UTC(2026, 10, 29, 9, 30) }],
  });
  assert.strictEqual(new URL(env.navigated[1]).searchParams.get('from_ts'), '2026-11-29T09:00:00.000Z');
}

// chart: themed, connected by default, disposed through onElementCleanup.
{
  const env = load();
  const connected = [];
  const cleanups = [];
  let disposed = 0;
  env.window.SOBS.echartsTheme = () => 'dark';
  env.window.SOBS.onElementCleanup = (el, fn) => cleanups.push(fn);
  env.window.echarts = {
    init: (el, theme) => ({ theme, dispose: () => { disposed++; }, resize: () => {} }),
    connect: (group) => connected.push(group),
  };
  const a = env.ui.chart({});
  assert.strictEqual(a.theme, 'dark');
  assert.strictEqual(a.group, 'sobs-page');
  const b = env.ui.chart({}, { connect: false });
  assert.strictEqual(b.group, undefined);
  assert.deepStrictEqual(connected, ['sobs-page']);
  cleanups.forEach((fn) => fn());
  assert.strictEqual(disposed, 2);
}

// panel.open: one offcanvas inside #mainContent, text via textContent, focus returns on close.
{
  function node(tag) {
    const handlers = {};
    return {
      tag, handlers, children: [], attrs: {}, hidden: false, isConnected: false,
      setAttribute(k, v) { this.attrs[k] = String(v); },
      append(...kids) { kids.forEach((k) => { k.isConnected = true; this.children.push(k); }); },
      replaceChildren(...kids) { this.children = []; this.append(...kids); },
      addEventListener(name, fn) { handlers[name] = fn; },
      set innerHTML(_v) { throw new Error('innerHTML is not allowed'); },
    };
  }
  const all = (n) => [n, ...n.children.flatMap(all)];

  const main = Object.assign(node('div'), { querySelectorAll: () => [] });
  const env = load({ main });
  env.window.SOBS.onElementCleanup = () => {};
  let shown = 0;
  const instance = { show: () => { shown++; }, dispose: () => {} };
  env.window.bootstrap = { Offcanvas: { getOrCreateInstance: () => instance } };
  // The vm context holds its own `document`; give it createElement.
  env.document.createElement = node;

  let focused = 0;
  const row = { isConnected: true, focus: () => { focused++; } };
  const body = node('dl');
  env.ui.panel.open({ title: '<img>', body, permalink: '/traces/view?trace_id=1', returnFocus: row });
  assert.strictEqual(main.children.length, 1);
  const el = main.children[0];
  assert.ok(el.className.split(' ').includes('offcanvas-end'));
  assert.ok(all(el).some((n) => n.textContent === '<img>'));
  assert.ok(all(el).includes(body));
  const link = all(el).find((n) => n.tag === 'a');
  assert.strictEqual(link.href, '/traces/view?trace_id=1');
  assert.strictEqual(link.hidden, false);
  assert.ok(all(el).some((n) => n.tag === 'button' && n.attrs['aria-label'] === 'Close'));

  env.ui.panel.open({ title: 'second', body: node('p') });
  assert.strictEqual(main.children.length, 1, 'panel is reused');
  assert.strictEqual(link.hidden, true, 'no permalink, no link');
  assert.strictEqual(shown, 2);

  env.ui.panel.open({ title: 'third', body: node('p'), returnFocus: row });
  el.handlers['hidden.bs.offcanvas']();
  assert.strictEqual(focused, 1);
}

console.log('sobs-ui.js: ok');
