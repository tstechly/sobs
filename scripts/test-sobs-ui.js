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

// Time pill "Custom range": unhides the wrappers around From/To, focuses From, wired once.
{
  const button = stubElement({ 'data-sobs-custom-from': 'f', 'data-sobs-custom-to': 't' });
  const env = load({ main: mainWith({ '[data-sobs-custom-from]': [button] }) });
  const wrappers = { f: { hidden: true }, t: { hidden: true } };
  let focused = 0;
  const input = (id) => ({
    closest: (sel) => (sel === '[hidden]' && wrappers[id].hidden ? wrappers[id] : null),
    focus: () => { focused++; },
  });
  const inputs = { f: input('f'), t: input('t') };
  const getMain = env.document.getElementById;
  env.document.getElementById = (id) => inputs[id] || getMain(id);
  env.ui.init();
  env.ui.init();
  assert.deepStrictEqual(button.on.calls.map((c) => c.name), ['click']);
  button.on.calls[0].fn();
  button.on.calls[0].fn(); // already visible: only refocus
  assert.deepStrictEqual([wrappers.f.hidden, wrappers.t.hidden, focused], [false, false, 2]);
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

// static/sobs-ui.css (spec 11 §2.2): selector scope, token block, contrast.
{
  const css = fs
    .readFileSync(path.join(__dirname, '..', 'static', 'sobs-ui.css'), 'utf8')
    .replace(/\/\*[\s\S]*?\*\//g, '');
  const tokenSelectors = { ':root': 'light', "[data-bs-theme='dark']": 'dark' };
  const tokens = {};
  for (const [, rawSelector, body] of css.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
    const selector = rawSelector.trim();
    const theme = tokenSelectors[selector];
    if (theme) {
      // Literal hex only: svcColor and the charts hand these to canvas.
      tokens[theme] = Object.fromEntries(
        [...body.matchAll(/(--sobs-[\w-]+):\s*([^;]+);/g)].map((m) => [m[1], m[2].trim()])
      );
      continue;
    }
    assert.doesNotMatch(body, /#[0-9a-f]{3,8}\b|\b(rgb|hsl|oklch|oklab)a?\(/i, `colour outside tokens: ${selector}`);
    for (const part of selector.split(/,(?![^(]*\))/)) {
      assert.match(part, /\.sobs-/, `unscoped selector: ${part}`);
      for (const [, cls] of part.matchAll(/\.([A-Za-z][\w-]*)/g)) {
        assert.ok(cls.startsWith('sobs-'), `class without sobs- prefix: ${part}`);
      }
    }
  }

  const rgb = (hex) => {
    assert.match(hex, /^#[0-9a-f]{6}$/, `token is not a hex literal: ${hex}`);
    return [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16));
  };
  const linear = (c) => (c / 255 <= 0.04045 ? c / 255 / 12.92 : ((c / 255 + 0.055) / 1.055) ** 2.4);
  const luminance = (c) => 0.2126 * linear(c[0]) + 0.7152 * linear(c[1]) + 0.0722 * linear(c[2]);
  const contrast = (a, b) => {
    const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
    return (hi + 0.05) / (lo + 0.05);
  };
  const oklab = (c) => {
    const [r, g, b] = c.map(linear);
    const l = Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b);
    const m = Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b);
    const s = Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b);
    return [
      0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s,
      1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s,
      0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s,
    ];
  };
  // OKLCH hue in degrees; red and amber sit roughly between 0 and 100.
  const hue = (c) => {
    const [, a, b] = oklab(c);
    return ((Math.atan2(b, a) * 180) / Math.PI + 360) % 360;
  };

  // Bootstrap 5.3 row backgrounds: --bs-body-bg, --bs-tertiary-bg, .table-hover, and
  // base.html's light .table-dark hover (--bs-secondary-bg).
  const backgrounds = {
    light: ['#ffffff', '#f8f9fa', '#ececec', '#e9ecef'],
    dark: ['#212529', '#2b3035', '#323539'],
  };
  const names = [
    ...['error', 'warn', 'info', 'debug', 'unset'].map((l) => `--sobs-lvl-${l}`),
    ...Array.from({ length: 12 }, (_, i) => `--sobs-svc-${i}`),
  ];
  for (const [theme, bgs] of Object.entries(backgrounds)) {
    assert.deepStrictEqual(Object.keys(tokens[theme]).sort(), [...names].sort(), `${theme} tokens`);
    assert.strictEqual(new Set(Object.values(tokens[theme])).size, names.length, `${theme} duplicates`);
    // The service colours must stay distinguishable from each other.
    const svcLabs = names.filter((n) => n.startsWith('--sobs-svc-')).map((n) => oklab(rgb(tokens[theme][n])));
    const closest = Math.min(...svcLabs.flatMap((a, i) =>
      svcLabs.slice(i + 1).map((b) => Math.hypot(a[0] - b[0], a[1] - b[1], a[2] - b[2]))));
    assert.ok(closest >= 0.11, `${theme} service colours too close: ${closest.toFixed(3)}`);
    const ratios = names.map((name) => {
      const colour = rgb(tokens[theme][name]);
      const worst = Math.min(...bgs.map((bg) => contrast(colour, rgb(bg))));
      // Stripes, dots and chart series are non-text: 3:1.
      assert.ok(worst >= 3, `${theme} ${name} is ${worst.toFixed(2)}:1`);
      if (name.startsWith('--sobs-svc-')) {
        const h = hue(colour);
        assert.ok(h >= 100 && h <= 350, `${theme} ${name} looks red or amber (hue ${h.toFixed(0)})`);
      }
      return `${name.slice(7)} ${worst.toFixed(2)}`;
    });
    // Kit text keeps Bootstrap's colours: --bs-body-color, and --bs-secondary-color (75% alpha).
    const text = rgb({ light: '#212529', dark: '#dee2e6' }[theme]);
    for (const [label, alpha] of [['body text', 1], ['secondary text', 0.75]]) {
      const worst = Math.min(...bgs.map((bg) => {
        const under = rgb(bg);
        return contrast(text.map((c, i) => c * alpha + under[i] * (1 - alpha)), under);
      }));
      assert.ok(worst >= 4.5, `${theme} ${label} is ${worst.toFixed(2)}:1`);
      ratios.push(`${label} ${worst.toFixed(2)}`);
    }
    if (process.argv.includes('--contrast')) console.log(`${theme} (worst row background): ${ratios.join(', ')}`);
  }
}

// sobs-timezone.js: data-ts-format="short" is opt-in (spec 11 §3.4). Every legacy page loads
// this script, so elements without the attribute are pinned to their exact old output.
{
  const tzSource = fs.readFileSync(path.join(__dirname, '..', 'static', 'sobs-timezone.js'), 'utf8');
  const render = (zone, utc, attrs = {}) => {
    const all = { 'data-utc-ts': utc, ...attrs };
    const el = {
      textContent: '',
      getAttribute: (k) => (k in all ? all[k] : null),
      setAttribute: (k, v) => { all[k] = v; },
    };
    const window = {};
    vm.runInContext(tzSource, vm.createContext({
      window,
      document: { querySelectorAll: () => [el] },
      localStorage: { getItem: () => zone },
    }));
    window.sobsTimezone.refreshTimestamps();
    return [el.textContent, all.title];
  };
  const ts = '2026-11-29 04:10:23.960123';
  const utcTitle = 'UTC: 2026-11-29 04:10:23 | UTC: 2026-11-29 04:10:23';
  const tokyoTitle = 'UTC: 2026-11-29 04:10:23 | Asia/Tokyo: 2026-11-29 13:10:23';
  assert.deepStrictEqual(render('UTC', ts), ['2026-11-29 04:10:23', utcTitle]);
  assert.deepStrictEqual(render('Asia/Tokyo', ts), ['2026-11-29 13:10:23', tokyoTitle]);
  assert.deepStrictEqual(render('UTC', ts, { 'data-tz-seconds': '0' }), ['2026-11-29 04:10', utcTitle]);
  assert.deepStrictEqual(render('UTC', ts, { 'data-ts-format': 'long' }), ['2026-11-29 04:10:23', utcTitle]);

  const short = { 'data-ts-format': 'short' };
  assert.deepStrictEqual(render('UTC', ts, short), ['Nov 29 04:10:23.960', utcTitle]);
  assert.deepStrictEqual(render('Asia/Tokyo', ts, short), ['Nov 29 13:10:23.960', tokyoTitle]);
  // The zone moves the month; single-digit days stay padded so the column lines up.
  assert.strictEqual(render('Asia/Tokyo', '2026-11-30 23:30:00.007', short)[0], 'Dec 01 08:30:00.007');
  assert.strictEqual(render('America/New_York', '2027-01-01T02:00:05Z', short)[0], 'Dec 31 21:00:05.000');
}

console.log('sobs-ui.js: ok');
