// What the browser tool runs in the page: the list of its controls and what
// a step needs of one. It answers with plain data.
(() => {
  const SELECTOR = 'a[href],button,input:not([type=hidden]),select,textarea,summary,[contenteditable=""],[contenteditable=true],[onclick],' +
    ['button', 'link', 'tab', 'checkbox', 'radio', 'switch', 'menuitem', 'option', 'combobox', 'slider'].map((r) => `[role=${r}]`).join(',');
  const KEY = Symbol.for('codeye.controls');
  const list = () => window[KEY] || [];
  const visible = (e) => {
    const r = e.getBoundingClientRect(), s = getComputedStyle(e);
    return r.width > 0 && r.height > 0 && s.visibility !== 'hidden' && s.display !== 'none';
  };
  const clean = (s, n) => (s || '').trim().replace(/\s+/g, ' ').slice(0, n);
  // A label may hold its control: the options of a select are not its name.
  const words = (l) => {
    const walk = document.createTreeWalker(l, NodeFilter.SHOW_TEXT);
    let s = '';
    while (walk.nextNode()) if (!walk.currentNode.parentElement.closest('select,textarea,button,script,style')) s += walk.currentNode.data + ' ';
    return s.trim();
  };
  const label = (e) => clean(e.getAttribute('aria-label') || (e.labels && e.labels[0] && words(e.labels[0])) ||
    (e.tagName === 'SELECT' ? '' : e.innerText) || e.placeholder || e.title || e.name || e.alt || (e.type === 'submit' ? e.value : '') || e.id, 80);
  const collect = (root, out) => {
    for (const e of root.querySelectorAll('*')) {
      if (e.matches(SELECTOR) && visible(e)) out.push(e);
      if (e.shadowRoot) collect(e.shadowRoot, out);
    }
    return out;
  };
  const describe = (e) => {
    const tag = e.tagName.toLowerCase(), role = e.getAttribute('role');
    let s = tag + (tag === 'input' ? ':' + e.type : role ? ':' + role : '') + ' ' + JSON.stringify(label(e));
    if (tag === 'a') s += ' -> ' + clean(e.getAttribute('href'), 200);
    if (tag === 'input' && (e.type === 'checkbox' || e.type === 'radio')) s += e.checked ? ' = on' : ' = off';
    else if (tag === 'input' && e.type === 'password') s += ` = ${e.value.length} characters`;
    else if (tag === 'select') s += ' = ' + JSON.stringify([...e.selectedOptions].map((o) => clean(o.text, 60)).join(', ')) + ' options: ' + clean([...e.options].map((o) => clean(o.text, 60)).join(' | '), 400);
    else if ((tag === 'input' && !['submit', 'button', 'reset', 'image'].includes(e.type)) || tag === 'textarea') s += ' = ' + JSON.stringify(clean(e.value, 120));
    for (const a of ['aria-checked', 'aria-selected', 'aria-expanded', 'aria-pressed']) if (e.hasAttribute(a)) s += ` ${a}=${e.getAttribute(a)}`;
    if (e.disabled || e.getAttribute('aria-disabled') === 'true') s += ' (disabled)';
    if (e.readOnly) s += ' (read only)';
    if (e.getRootNode().activeElement === e) s += ' (focused)';
    if (e.validity && !e.validity.valid) s += ' (not accepted: ' + clean(e.validationMessage, 120) + ')';
    return s;
  };
  const changed = (e) => {
    e.dispatchEvent(new Event('input', { bubbles: true, composed: true }));
    e.dispatchEvent(new Event('change', { bubbles: true }));
  };
  const VALUE_TYPES = ['date', 'time', 'datetime-local', 'month', 'week', 'color', 'range'];
  return {
    look() {
      const all = collect(document, []), root = document.documentElement;
      Object.defineProperty(window, KEY, { value: all, configurable: true });
      return {
        url: location.href, title: document.title, width: innerWidth, height: innerHeight,
        pageWidth: root ? root.scrollWidth : 0, viewport: !!document.querySelector('meta[name=viewport]'), frames: document.querySelectorAll('iframe,frame').length,
        text: (document.body ? document.body.innerText : '').replace(/[ \t]+\n/g, '\n').replace(/\n{2,}/g, '\n').slice(0, 20000),
        controls: all.slice(0, 200).map(describe), all: all.length,
      };
    },
    // at scrolls control n into view and gives the point to click.
    at(n) {
      const e = list()[n - 1];
      if (!e || !e.isConnected) return null;
      e.scrollIntoView({ block: 'center', inline: 'center', behavior: 'instant' });
      const r = e.getBoundingClientRect(), x = r.x + r.width / 2, y = r.y + r.height / 2;
      let top = document.elementFromPoint(x, y);
      while (top && top.shadowRoot && top.shadowRoot.elementFromPoint(x, y) && top.shadowRoot.elementFromPoint(x, y) !== top) top = top.shadowRoot.elementFromPoint(x, y);
      const own = !top || top === e || e.contains(top) || top.contains(e) || (e.labels && [...e.labels].some((l) => l.contains(top)));
      return { x, y, name: label(e), tag: e.tagName.toLowerCase(), disabled: !!e.disabled, covered: own ? '' : top.tagName.toLowerCase() + ' ' + JSON.stringify(clean(top.innerText || top.className, 60)) };
    },
    // edit makes control n ready for typed text and says how it takes it.
    edit(n) {
      const e = list()[n - 1];
      if (!e || !e.isConnected) return null;
      const tag = e.tagName.toLowerCase(), name = label(e);
      if (e.disabled || e.readOnly) return { name, how: 'locked' };
      if (tag === 'select') return { name, how: 'select' };
      if (tag === 'input' && e.type === 'file') return { name, how: 'file' };
      if (tag === 'input' && VALUE_TYPES.includes(e.type)) return { name, how: 'value' };
      if (tag === 'input' && ['checkbox', 'radio', 'submit', 'button', 'reset', 'image'].includes(e.type)) return { name, how: 'none' };
      if (tag !== 'input' && tag !== 'textarea' && !e.isContentEditable) return { name, how: 'none' };
      e.scrollIntoView({ block: 'center', behavior: 'instant' });
      e.focus();
      if (e.select) e.select();
      else getSelection().selectAllChildren(e);
      return { name, how: 'text' };
    },
    // value sets a control that takes no typed text; the page's framework
    // sees it through the element's own setter.
    value(n, v) {
      const e = list()[n - 1];
      if (!e || !e.isConnected) return null;
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set.call(e, v);
      changed(e);
      return { name: label(e), ok: e.value === v };
    },
    option(n, v) {
      const e = list()[n - 1];
      if (!e || !e.isConnected) return null;
      if (e.tagName !== 'SELECT') return { name: label(e), how: 'none' };
      if (e.disabled) return { name: label(e), how: 'locked' };
      const o = [...e.options].find((o) => clean(o.text, 1000) === clean(v, 1000)) || [...e.options].find((o) => o.value === v);
      if (!o) return { name: label(e), how: 'missing', options: [...e.options].slice(0, 50).map((o) => clean(o.text, 60)) };
      o.selected = true;
      changed(e);
      return { name: label(e), how: 'select' };
    },
    element: (n) => list()[n - 1],
  };
})()
