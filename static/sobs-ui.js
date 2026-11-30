/**
 * SOBS UI kit (spec 11 §2.3), exposed as window.SOBS.ui.
 * Pages load it from inside #mainContent, so it runs again on every boosted swap: everything
 * below the guard happens once.
 */
(function () {
  'use strict';

  window.SOBS = window.SOBS || {};
  if (window.SOBS.ui) return;

  var GROUP = 'sobs-page';
  var PALETTE_SIZE = 12;

  // FNV-1a 32-bit over UTF-16 code units.
  // ponytail: 12 colours, so two services can share one; grow the palette if users get confused.
  function svcIndex(name) {
    if (!name) return -1;
    var h = 0x811c9dc5;
    for (var i = 0; i < name.length; i++) {
      h ^= name.charCodeAt(i);
      h = Math.imul(h, 0x01000193) >>> 0;
    }
    return h % PALETTE_SIZE;
  }

  function svcToken(name) {
    var i = svcIndex(name);
    return i < 0 ? '--bs-secondary-color' : '--sobs-svc-' + i;
  }

  // The resolved colour, for canvas charts.
  function svcColor(name) {
    return window.SOBS.cssVar(svcToken(name));
  }

  // opts.connect === false keeps a chart out of the shared hover crosshair.
  function chart(el, opts) {
    var inst = window.echarts.init(el, window.SOBS.echartsTheme());
    if (!opts || opts.connect !== false) {
      inst.group = GROUP;
      window.echarts.connect(GROUP);
    }
    var observer = null;
    if (window.ResizeObserver) {
      observer = new window.ResizeObserver(function () { inst.resize(); });
      observer.observe(el);
    }
    window.SOBS.onElementCleanup(el, function () {
      if (observer) observer.disconnect();
      inst.dispose();
    });
    return inst;
  }

  // Drag-zoom sets the page's time window. Expects a time axis (epoch milliseconds).
  function zoomToWindow(inst) {
    inst.on('datazoom', function (evt) {
      // Toolbox zoom puts the values in the event (its component is hidden from getOption());
      // slider and inside zoom send percentages, so the values come from the option.
      var zoom = (evt && evt.batch && evt.batch[0]) || evt || {};
      if (zoom.startValue == null) zoom = (inst.getOption().dataZoom || [])[0] || {};
      var from = Number(zoom.startValue);
      var to = Number(zoom.endValue);
      // Below 1e11 ms is a category index, not a timestamp.
      if (!(from > 1e11 && to > from)) return;
      var url = new URL(window.location.href);
      url.searchParams.delete('range');
      url.searchParams.delete('offset');
      url.searchParams.set('from_ts', new Date(from).toISOString());
      url.searchParams.set('to_ts', new Date(to).toISOString());
      window.location.assign(url.toString());
    });
  }

  function make(tag, className) {
    var el = document.createElement(tag);
    if (className) el.className = className;
    return el;
  }

  function createPanel() {
    var p = {
      el: make('div', 'offcanvas offcanvas-end sobs-panel'),
      title: make('h5', 'offcanvas-title sobs-panel-title'),
      body: make('div', 'offcanvas-body'),
      link: make('a', 'sobs-panel-link'),
      returnFocus: null,
      open: false,
      instance: null
    };
    var header = make('div', 'offcanvas-header');
    var close = make('button', 'btn-close');
    close.type = 'button';
    close.setAttribute('data-bs-dismiss', 'offcanvas');
    close.setAttribute('aria-label', 'Close');
    p.title.id = 'sobs-panel-title';
    p.link.textContent = 'Open full page';
    header.append(p.title, p.link, close);
    p.el.append(header, p.body);
    p.el.setAttribute('tabindex', '-1');
    p.el.setAttribute('aria-labelledby', p.title.id);

    // Inside #mainContent, so a boosted swap removes it.
    document.getElementById('mainContent').append(p.el);
    p.instance = window.bootstrap.Offcanvas.getOrCreateInstance(p.el);
    p.el.addEventListener('hidden.bs.offcanvas', function () {
      p.open = false;
      if (p.returnFocus && p.returnFocus.isConnected) p.returnFocus.focus();
    });
    window.SOBS.onElementCleanup(p.el, function () {
      p.instance.dispose();
      // Swapped away while open: Bootstrap's scroll lock on <body> would otherwise stay.
      if (p.open) {
        document.body.style.removeProperty('overflow');
        document.body.style.removeProperty('padding-right');
      }
    });
    return p;
  }

  var panel = {
    current: null,
    // body is a DOM node; title is plain text; permalink is built server-side.
    open: function (opts) {
      var current = panel.current;
      if (!current || !current.el.isConnected) current = panel.current = createPanel();
      current.title.textContent = opts.title || '';
      current.body.replaceChildren(opts.body);
      current.link.hidden = !opts.permalink;
      if (opts.permalink) current.link.href = opts.permalink;
      current.returnFocus = opts.returnFocus || null;
      current.open = true;
      current.instance.show();
    }
  };

  // Rows announce activation with a bubbling `sobs:row-open` event; the page fills the panel.
  function wireRow(row) {
    // A property, not an attribute: htmx history snapshots keep attributes but drop listeners.
    if (row.sobsWired) return;
    row.sobsWired = true;

    function activate(evt) {
      if (evt.target.closest('a, button, input, summary, label')) return false;
      if (String(window.getSelection())) return false;
      row.dispatchEvent(new CustomEvent('sobs:row-open', { bubbles: true }));
      return true;
    }
    row.addEventListener('click', activate);
    row.addEventListener('keydown', function (evt) {
      if (evt.key !== 'Enter' && evt.key !== ' ') return;
      if (activate(evt)) evt.preventDefault();
    });
  }

  // The time pill's "Custom range": unhide the page's From/To inputs and focus From.
  function wireCustomRange(button) {
    if (button.sobsWired) return;
    button.sobsWired = true;
    button.addEventListener('click', function () {
      var from = document.getElementById(button.getAttribute('data-sobs-custom-from'));
      var to = document.getElementById(button.getAttribute('data-sobs-custom-to'));
      [from, to].forEach(function (input) {
        var wrapper = input && input.closest('[hidden]');
        if (wrapper) wrapper.hidden = false;
      });
      if (from) from.focus();
    });
  }

  // Idempotent. Call it again after inserting rows.
  function init() {
    var root = document.getElementById('mainContent');
    if (!root) return;
    root.querySelectorAll('[data-svc]').forEach(function (el) {
      // var() rather than the resolved colour, so a theme switch applies without a reload.
      el.style.setProperty('--svc', 'var(' + svcToken(el.getAttribute('data-svc')) + ')');
    });
    root.querySelectorAll('[data-sobs-row]').forEach(wireRow);
    root.querySelectorAll('[data-sobs-custom-from]').forEach(wireCustomRange);
  }

  window.SOBS.ui = {
    svcIndex: svcIndex,
    svcColor: svcColor,
    chart: chart,
    zoomToWindow: zoomToWindow,
    panel: panel,
    init: init
  };

  // The script tag sits above the rows it wires, so wait for the document or the htmx settle.
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', init);
  } else {
    init();
  }
  document.body.addEventListener('htmx:afterSettle', init);
})();
