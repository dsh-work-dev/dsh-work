import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import test from 'node:test';

const SHELL = 'http://wails.localhost';

// Load the DSH client plugin framed by a fake shell, with a fake shortcut catalog.
async function framed(entries, {status = 'ready', fixed = [], handles = () => true, publicServices = true, sidebarCollapsed = false, servicesPresent = true, sidebarRight = undefined, modals = [], controls = [], candidates = [], headerParts = [], primaryFill = 'rgb(17, 17, 17)'} = {}) {
  const source = await readFile(new URL('./client.js', import.meta.url), 'utf8');
  let definition;
  const listeners = {};
  const docListeners = {};
  const externalCalls = [];
  const posted = [];
  const dispatched = [];
  const fontEvents = [];
  const publicCalls = [];
  const observers = [];
  const appended = [];
  let collapsed = sidebarCollapsed;
  const layoutFrame = {
    style: {gridTemplateColumns: '280px minmax(400px, 1fr) minmax(0px, 0px)'},
    hasAttribute: name => name === 'data-sidebar-collapsed' && collapsed,
  };
  const root = {querySelector: selector => selector === '[style*="grid-template-columns"]' ? layoutFrame : null};
  globalThis.MutationObserver = class {
    constructor(callback) { this.callback = callback; observers.push(this); }
    observe() { this.callback(); }
    disconnect() {}
  };
  const parent = {postMessage: (message, origin) => posted.push({message, origin})};
  globalThis.requestAnimationFrame = fn => setTimeout(fn, 0);
  globalThis.cancelAnimationFrame = id => clearTimeout(id);
  globalThis.CSS = {supports: (property, value) => property === 'color' ? /^(#[0-9a-f]{3,8}|rgba?\(.*\))$/i.test(value) : !/url\(/.test(value)};
  globalThis.getComputedStyle = element => {
    if (element.style?.cssText?.includes('--dsw-alias-button-primary-fill')) return {backgroundColor: primaryFill};
    if (element.style?.cssText?.includes('--dsw-alias-button-info-fill')) return {backgroundColor: 'rgba(0, 0, 0, 0)'};
    return element.computed ?? {getPropertyValue: () => ''};
  };
  globalThis.KeyboardEvent = class { constructor(type, init) { Object.assign(this, init, {type}); } };
  globalThis.location = {href: 'http://127.0.0.1:4000/', hash: ''};
  globalThis.__DSH_WORK_ORIGINS__ = {same: (a, b) => new URL(a).origin === new URL(b).origin};
  globalThis.WorkerBridge = {workerFetch: async path => { externalCalls.push(path); return {ok: true}; }};
  globalThis.window = {
    parent,
    location: {ancestorOrigins: [SHELL]},
    __ModuleLoader__: {load: value => { definition = value; }},
    addEventListener: (type, fn) => { (listeners[type] ??= []).push(fn); },
    removeEventListener: (type, fn) => { listeners[type] = (listeners[type] ?? []).filter(x => x !== fn); },
  };
  globalThis.fetch = () => new Promise(() => {});
  globalThis.document = {
    visibilityState: 'visible',
    activeElement: null,
    hasFocus: () => true,
    addEventListener: (type, fn) => { (docListeners[type] ??= []).push(fn); },
    removeEventListener: (type, fn) => { docListeners[type] = (docListeners[type] ?? []).filter(x => x !== fn); },
    fonts: {dispatchEvent: event => { fontEvents.push(event.type); return true; }},
    head: {append: element => { appended.push(element); }},
    createElement: tag => ({tagName: tag, dataset: {}, style: {}, isConnected: false, remove() { appended.splice(appended.indexOf(this), 1); }}),
    createComment: text => ({nodeType: 8, data: text, remove() { this.removed = true; }}),
    body: {
      attributes: {},
      append(element) { element.isConnected = true; },
      hasAttribute(name) { return name in this.attributes; },
      setAttribute(name, value) { this.attributes[name] = value; },
      removeAttribute(name) { delete this.attributes[name]; },
      dispatchEvent: event => {
        dispatched.push(event);
        if (handles(event)) event.defaultPrevented = true;
        return !event.defaultPrevented;
      },
    },
    documentElement: {},
    querySelectorAll: selector => {
      if (selector === '[data-dsh-work-control]') return controls;
      if (selector === '[data-plugin-header-part]') return headerParts;
      if (selector.includes(':not([data-dsh-work-control])')) return candidates.filter(el => !('data-dsh-work-control' in (el.attributes ?? {})));
      return modals;
    },
    getElementById: id => id === 'root' ? root : null,
    querySelector: selector => root.querySelector(selector),
  };
  new Function(source)();
  let snapshot = entries;
  let notify;
  const uiWorkspace = publicServices ? {startSession: () => publicCalls.push('session.new')} : {};
  const layout = publicServices ? {toggleSidebar: () => {
    publicCalls.push('sidebar.left.toggle');
    collapsed = !collapsed;
    observers.forEach(observer => observer.callback());
  }} : {};
  const theme = {
    themes: [{id: 'light', colorScheme: 'light', tokens: {}}, {id: 'dark', colorScheme: 'dark', tokens: {}}],
    preference: 'system',
    register(definition) {
      this.themes.push(definition);
      return () => {
        this.themes = this.themes.filter(item => item !== definition);
        if (this.preference === definition.id) this.preference = 'system';
      };
    },
    setTheme(id) { this.preference = id; themeListeners.forEach(fn => fn({preference: id, themes: this.themes})); },
  };
  const themeListeners = [];
  const slotEntries = [];
  const ctx = {
    theme,
    on: (name, fn) => { if (name === 'theme/change') themeListeners.push(fn); },
    slots: {inject: (_, fn) => fn(), register: (options, component) => { slotEntries.push({options, component}); return () => {}; }},
    sessions: {list: {getSnapshot: () => ({byId: {}})}},
    effect: fn => { fn(); },
    // Like Cordis, a callback runs only once every dependency is available.
    inject(deps, callback) { if (deps.every(dep => ctx[dep] !== undefined)) callback(ctx); },
    shortcuts: {
      catalog: {getSnapshot: () => snapshot, subscribe: fn => { notify = fn; return () => {}; }},
      config: {getSnapshot: () => ({status}), subscribe: () => () => {}},
      fixedCatalog: {getSnapshot: () => fixed, subscribe: () => () => {}},
    },
    uiWorkspace: servicesPresent ? uiWorkspace : undefined,
    layout: servicesPresent ? layout : undefined,
    sidebarRight,
  };
  definition.factory(() => undefined).apply(ctx);
  await new Promise(resolve => setTimeout(resolve, 0));
  const emit = (type, event) => (listeners[type] ?? []).forEach(fn => fn(event));
  const emitDoc = (type, event) => (docListeners[type] ?? []).forEach(fn => fn(event));
  return {posted, dispatched, fontEvents, publicCalls, externalCalls, emit, emitDoc, parent, theme, themeListeners, slotEntries, appended, update(next) { snapshot = next; notify(); }};
}
const entry = (id, binding, keys = [], extra = {}) => ({id, label: id, keys, binding, conflicts: [], issue: null, ...extra});
const messages = (posted, type) => posted.filter(p => p.message.type === type).map(p => p.message);
const catalogs = posted => posted.filter(p => p.message.type === 'dsh-work/catalog').map(p => p.message.commands);

test('reports its built-in component handshake to the shell', async () => {
  const shell = await framed([]);
  assert.deepEqual(messages(shell.posted, 'dsh-work/component-ready'), [{version: 1, type: 'dsh-work/component-ready', id: 'shell'}]);
});

test('reports only the menu commands with their current binding', async () => {
  const shell = await framed([
    entry('session.new', {code: 'KeyN', modifiers: ['control', 'alt']}, ['Ctrl', 'Alt', 'N']),
    entry('terminal.new', null),
    entry('plugin.private', {code: 'KeyP', modifiers: ['control']}, ['Ctrl', 'P']),
  ]);
  assert.equal(shell.posted[0].origin, SHELL);
  assert.deepEqual(catalogs(shell.posted).at(-1), [
    {id: 'session.new', keys: ['Ctrl', 'Alt', 'N'], state: 'ready'},
    {id: 'terminal.new', keys: [], state: 'unbound'},
    {id: 'sidebar.left.toggle', keys: [], state: 'ready'},
  ]);
  shell.update([entry('session.new', null)]);
  assert.deepEqual(catalogs(shell.posted).at(-1), [
    {id: 'session.new', keys: [], state: 'ready'},
    {id: 'sidebar.left.toggle', keys: [], state: 'ready'},
  ]);
});

test('reports bindings the menu cannot run as unavailable', async () => {
  const bound = {code: 'KeyN', modifiers: ['control']};
  const shell = await framed([
    entry('session.new', bound, ['Ctrl', 'N'], {conflicts: ['plugin.other']}),
    entry('terminal.new', bound, ['Ctrl', 'N'], {issue: 'reserved'}),
    entry('browser.new', {code: 'KeyK', modifiers: ['control'], secondCode: 'KeyB'}, ['Ctrl', 'K', 'B']),
  ]);
  assert.deepEqual(catalogs(shell.posted).at(-1).map(command => command.state), ['ready', 'unavailable', 'unavailable', 'ready']);
  const loading = await framed([entry('session.new', bound, ['Ctrl', 'N'])], {status: 'loading', publicServices: false});
  assert.deepEqual(catalogs(loading.posted).at(-1), [
    {id: 'session.new', keys: [], state: 'unavailable'},
    {id: 'sidebar.left.toggle', keys: [], state: 'unavailable'},
  ]);
});

test('tells the shell whether DSH took the command', async () => {
  const shell = await framed([
    entry('session.new', {code: 'KeyN', modifiers: ['control']}),
    entry('terminal.new', {code: 'Backquote', modifiers: ['control']}),
    entry('browser.new', null),
  ], {handles: event => event.code === 'KeyN'});
  for (const id of ['session.new', 'terminal.new', 'browser.new']) {
    shell.emit('message', {source: shell.parent, origin: SHELL, data: {version: 1, type: 'dsh-work/command', id}});
  }
  assert.deepEqual(messages(shell.posted, 'dsh-work/command-result').map(({id, handled}) => [id, handled]), [
    ['session.new', true], ['terminal.new', false], ['browser.new', false],
  ]);
  assert.equal(shell.dispatched.length, 1);
});

test('forwards window zoom and full-screen keys that DSH does not use', async () => {
  const shell = await framed([entry('plugin.zoom', {code: 'Digit0', modifiers: ['control']})], {
    fixed: [{id: 'fixed.fullscreen', bindings: [{code: 'F12', modifiers: []}]}],
  });
  const press = init => {
    const event = {key: '', ctrlKey: false, altKey: false, shiftKey: false, metaKey: false, defaultPrevented: false, ...init};
    event.preventDefault = () => { event.defaultPrevented = true; };
    shell.emit('keydown', event);
    return event.defaultPrevented;
  };
  assert.equal(press({code: 'Equal', ctrlKey: true}), true);
  assert.equal(press({code: 'Equal', ctrlKey: true, shiftKey: true}), true);
  assert.equal(press({code: 'NumpadSubtract', ctrlKey: true}), true);
  assert.equal(press({code: 'F11', key: 'F11'}), true);
  assert.equal(press({code: 'Digit0', ctrlKey: true}), false, 'DSH binds Ctrl+0');
  assert.equal(press({code: 'Equal', ctrlKey: true, altKey: true}), false);
  assert.equal(press({code: 'Equal', ctrlKey: true, defaultPrevented: true}), true);
  assert.deepEqual(messages(shell.posted, 'dsh-work/window-key').map(message => message.action), ['zoom-in', 'zoom-in', 'zoom-out', 'fullscreen']);
});

test('runs a command from the shell by dispatching its binding', async () => {
  const shell = await framed([entry('terminal.new', {code: 'Backquote', modifiers: ['control', 'shift']}, ['Ctrl', 'Shift', 'Backquote'])]);
  shell.emit('message', {source: shell.parent, origin: SHELL, data: {version: 1, type: 'dsh-work/command', id: 'terminal.new'}});
  assert.equal(shell.dispatched.length, 1);
  const event = shell.dispatched[0];
  assert.equal(event.type, 'keydown');
  assert.equal(event.code, 'Backquote');
  assert.equal(event.key, 'Backquote');
  assert.equal(event.ctrlKey, true);
  assert.equal(event.shiftKey, true);
  assert.equal(event.altKey, false);
  assert.equal(event.bubbles, true);
});

test('uses public Workspace and Layout services and reports the live sidebar state', async () => {
  const shell = await framed([], {sidebarCollapsed: true});
  assert.deepEqual(catalogs(shell.posted).at(-1), [
    {id: 'session.new', keys: [], state: 'ready'},
    {id: 'sidebar.left.toggle', keys: [], state: 'ready'},
  ]);
  assert.deepEqual(messages(shell.posted, 'dsh-work/sidebar-state').map(message => message.open), [false]);
  for (const id of ['session.new', 'sidebar.left.toggle']) {
    shell.emit('message', {source: shell.parent, origin: SHELL, data: {version: 1, type: 'dsh-work/command', id}});
  }
  assert.deepEqual(shell.publicCalls, ['session.new', 'sidebar.left.toggle']);
  assert.equal(shell.dispatched.length, 0);
  assert.deepEqual(messages(shell.posted, 'dsh-work/command-result').map(({id, handled}) => [id, handled]), [
    ['session.new', true], ['sidebar.left.toggle', true],
  ]);
  assert.deepEqual(messages(shell.posted, 'dsh-work/sidebar-state').map(message => message.open), [false, true]);
});
test('ignores commands from other origins, other windows or outside the menu', async () => {
  const shell = await framed([
    entry('session.new', {code: 'KeyN', modifiers: ['control']}),
    entry('plugin.private', {code: 'KeyP', modifiers: ['control']}),
  ]);
  shell.emit('message', {source: shell.parent, origin: 'http://evil.localhost', data: {type: 'dsh-work/command', id: 'session.new'}});
  shell.emit('message', {source: {}, origin: SHELL, data: {type: 'dsh-work/command', id: 'session.new'}});
  shell.emit('message', {source: shell.parent, origin: SHELL, data: {type: 'dsh-work/command', id: 'plugin.private'}});
  assert.equal(shell.dispatched.length, 0);
});

test('forwards Alt pressed alone and F10, but not Alt chords', async () => {
  const shell = await framed([]);
  const keys = () => shell.posted.filter(p => p.message.type === 'dsh-work/menu-key').map(p => p.message.key);
  let prevented = false;
  shell.emit('keydown', {key: 'F10', preventDefault: () => { prevented = true; }});
  assert.deepEqual(keys(), ['F10']);
  assert.equal(prevented, true);
  shell.emit('keydown', {key: 'Alt', repeat: false});
  shell.emit('keyup', {key: 'Alt'});
  assert.deepEqual(keys(), ['F10', 'Alt']);
  shell.emit('keydown', {key: 'Alt', repeat: false});
  shell.emit('keydown', {key: 'n', altKey: true});
  shell.emit('keyup', {key: 'Alt'});
  assert.deepEqual(keys(), ['F10', 'Alt']);
});

test('keeps the menu bridge when a profile lacks the workspace or layout service', async () => {
  const shell = await framed([entry('terminal.new', {code: 'Backquote', modifiers: ['control']}, ['Ctrl', '`'])], {servicesPresent: false});
  const commands = new Map(catalogs(shell.posted).at(-1).map(command => [command.id, command.state]));
  assert.equal(commands.get('terminal.new'), 'ready');
  assert.equal(commands.get('session.new'), 'unavailable');
  assert.equal(commands.get('sidebar.left.toggle'), 'unavailable');
  assert.deepEqual(messages(shell.posted, 'dsh-work/component-ready').map(message => message.id), ['shell']);
});

const appearance = (mode, tokens) => ({source: undefined, origin: SHELL, data: {version: 1, type: 'dsh-work/appearance', mode, tokens}});

test('paints DSH with the dsh-work appearance as a page-only theme', async () => {
  const shell = await framed([]);
  const send = (mode, tokens) => shell.emit('message', {...appearance(mode, tokens), source: shell.parent});
  send('dark', {'--dsw-alias-bg-base': '#101010', '--dsw-alias-brand-primary': 'rgb(1, 2, 3)'});
  const first = shell.theme.preference;
  assert.match(first, /^dsh-work-/);
  assert.deepEqual(shell.theme.themes.find(item => item.id === first), {id: first, colorScheme: 'dark', tokens: {'--dsw-alias-bg-base': '#101010', '--dsw-alias-brand-primary': 'rgb(1, 2, 3)'}});
  send('light', {'--dsw-alias-bg-base': '#ffffff'});
  assert.notEqual(shell.theme.preference, first);
  assert.equal(shell.theme.themes.some(item => item.id === first), false, 'the replaced theme stays registered');
  // DSH re-adopting its stored preference does not undo the dsh-work theme.
  const current = shell.theme.preference;
  shell.theme.setTheme('dark');
  assert.equal(shell.theme.preference, current);
});

test('ignores appearance values that are not DSH colour tokens', async () => {
  const shell = await framed([]);
  const send = tokens => shell.emit('message', {...appearance('dark', tokens), source: shell.parent});
  send({'--other-token': '#000000'});
  send({'--dsw-alias-bg-base': 'url(https://example.com/x.png)'});
  shell.emit('message', {...appearance('sepia', {'--dsw-alias-bg-base': '#000000'}), source: shell.parent});
  shell.emit('message', {...appearance('dark', {'--dsw-alias-bg-base': '#000000'}), source: {}});
  assert.equal(shell.theme.preference, 'system');
});

test('shadows the DSH Appearance row', async () => {
  const shell = await framed([]);
  assert.deepEqual(shell.slotEntries.map(entry => entry.options), [{name: 'settings.general.item', id: 'appearance', priority: -1}]);
  assert.equal(shell.slotEntries[0].component(), null);
});

test('reports a visible DSH modal and its mask colour', async () => {
  const mask = {getAttribute: name => name === 'aria-hidden' ? 'true' : null, className: 'x_mask', computed: {backgroundColor: 'rgba(0, 0, 0, 0.24)', backdropFilter: 'blur(4px)'}};
  const parent = {children: []};
  const modal = {parentElement: parent, getClientRects: () => [{}], computed: {display: 'block', visibility: 'visible'}};
  parent.children = [mask, modal];
  parent.parentElement = globalThis.document?.body;
  const shell = await framed([], {modals: [modal]});
  assert.deepEqual(messages(shell.posted, 'dsh-work/modal-mask'), [{version: 1, type: 'dsh-work/modal-mask', active: true, background: 'rgba(0, 0, 0, 0.24)', blur: 'blur(4px)'}]);
});

test('changes the interface font but keeps the DSH conversation font', async () => {
  const shell = await framed([]);
  globalThis.document.body.computed = {getPropertyValue: name => name === '--dsw-font-family' ? 'DSH Sans' : ''};
  shell.emit('message', {...appearance('light', {'--dsw-font-family': 'Tahoma, sans-serif', '--dsw-radius-sm': '0'}), source: shell.parent});
  const tokens = shell.theme.themes.find(item => item.id === shell.theme.preference).tokens;
  assert.equal(tokens['--dsw-font-family'], 'Tahoma, sans-serif');
  assert.equal(tokens['--dsw-radius-sm'], '0');
  assert.equal(tokens['--dsw-font-markdown-base-font-family'], 'DSH Sans');
  assert.equal(tokens['--dsw-font-markdown-h1-font-family'], 'DSH Sans');
});

test('redeclares DSH elevation from the dsh-work decoration values', async () => {
  const shell = await framed([]);
  shell.emit('message', {...appearance('light', {'--dsh-work-raised': '0 0 0 3px #111111, 6px 6px 0 #111111', '--dsh-work-floating': 'none', '--dsh-work-stroke': '0 0 0 3px #111111'}), source: shell.parent});
  const decorStyles = () => shell.appended.filter(node => node.dataset?.dshWork === 'decor');
  assert.equal(decorStyles().length, 1);
  assert.ok(decorStyles()[0].textContent.includes('--dsw-elevation-panel: var(--dsh-work-raised)'));
  assert.ok('data-dsh-work-decor' in globalThis.document.body.attributes);
  shell.emit('message', {...appearance('light', {'--dsh-work-raised': 'url(https://example.com/x)'}), source: shell.parent});
  assert.equal(shell.theme.themes.find(item => item.id === shell.theme.preference).tokens['--dsh-work-raised'], '0 0 0 3px #111111, 6px 6px 0 #111111');
});

test('removes dsh-work decoration and control marks when switching to empty tokens', async () => {
  const controls = ['button', 'field', 'select'].map(value => ({
    attributes: {'data-dsh-work-control': value},
    removeAttribute(name) { delete this.attributes[name]; },
  }));
  const shell = await framed([], {controls});
  shell.emit('message', {...appearance('light', {'--dsh-work-raised': '0 1px 2px #0003'}), source: shell.parent});
  const decorStyles = () => shell.appended.filter(node => node.dataset?.dshWork === 'decor');
  assert.equal(decorStyles().length, 1);
  assert.equal(globalThis.document.body.attributes['data-dsh-work-decor'], '');
  assert.ok(controls.every(element => element.attributes['data-dsh-work-control']));

  shell.emit('message', {...appearance('light', {}), source: shell.parent});
  assert.equal(globalThis.document.body.attributes['data-dsh-work-decor'], undefined);
  assert.ok(controls.every(element => !('data-dsh-work-control' in element.attributes)));
  assert.equal(decorStyles().length, 0, 'the injected decoration stylesheet is removed');
  assert.deepEqual(shell.theme.themes.find(item => item.id === shell.theme.preference).tokens, {});
});

// Every CSS-module class hook is a DSH-version risk; this list changes only on purpose.
test('lists the DSH class hooks the decoration depends on', async () => {
  const shell = await framed([]);
  shell.emit('message', {...appearance('light', {'--dsh-work-raised': 'none'}), source: shell.parent});
  const hooks = [...shell.appended[0].textContent.matchAll(/\[class\$="([^"]+)"\]/g)].map(match => match[1]);
  assert.deepEqual(hooks, [], 'controls are found by role and structure, not CSS-module classes');
});

test('styles DSH switches by structure with the measured dsh-work switch', async () => {
  const shell = await framed([]);
  shell.emit('message', {...appearance('light', {'--dsh-work-raised': 'none', '--dsh-work-switch-w': '38px', '--dsh-work-switch-on-track-bg': '#111111', '--dsh-work-switch-off-thumb-radius': '999px', '--dsh-work-button-border': '3px solid #111111'}), source: shell.parent});
  const tokens = shell.theme.themes.find(item => item.id === shell.theme.preference).tokens;
  assert.equal(tokens['--dsh-work-switch-w'], '38px');
  assert.equal(tokens['--dsh-work-button-border'], '3px solid #111111');
  const css = shell.appended.find(node => node.dataset?.dshWork === 'decor').textContent;
  assert.ok(css.includes('[role="switch"][aria-checked="true"]:has(> :only-child):not(:has(> :only-child > *))'));
  assert.ok(css.includes('[data-dsh-work-control="button"]'));
  assert.ok(!/class[$*^]?=/.test(css), 'no CSS-module class selectors');
});

function fakeButton({text = '', computed, rect = {left: 0, top: 0, right: 80, bottom: 32, width: 80, height: 32}, parentElement = null} = {}) {
  return {
    tagName: 'BUTTON',
    textContent: text,
    attributes: {},
    parentElement,
    previousElementSibling: null,
    nextElementSibling: null,
    computed: {
      borderTopStyle: 'solid', borderTopWidth: '1px', borderTopColor: 'rgb(17, 17, 17)',
      borderTopLeftRadius: '8px', borderTopRightRadius: '8px', borderBottomLeftRadius: '8px', borderBottomRightRadius: '8px',
      backgroundColor: 'rgba(0, 0, 0, 0)',
      ...computed,
    },
    closest: () => null,
    matches: () => false,
    getClientRects: () => [rect],
    getBoundingClientRect: () => rect,
    setAttribute(name, value) { this.attributes[name] = value; },
    removeAttribute(name) { delete this.attributes[name]; },
  };
}

test('classifies joined primary and secondary split buttons with flat inner corners and divider', async () => {
  const flexParent = {computed: {display: 'inline-flex', flexDirection: 'row', gap: '0px'}};
  const primaryStart = fakeButton({
    text: 'Add plugin',
    parentElement: flexParent,
    rect: {left: 0, top: 0, right: 90, bottom: 32, width: 90, height: 32},
    computed: {backgroundColor: 'rgb(17, 17, 17)', borderTopRightRadius: '0px', borderBottomRightRadius: '0px'},
  });
  const primaryEnd = fakeButton({
    text: '',
    parentElement: flexParent,
    rect: {left: 90, top: 0, right: 120, bottom: 32, width: 30, height: 32},
    computed: {backgroundColor: 'rgb(17, 17, 17)', borderTopLeftRadius: '0px', borderBottomLeftRadius: '0px'},
  });
  primaryStart.nextElementSibling = primaryEnd;
  primaryEnd.previousElementSibling = primaryStart;

  const secParent = {computed: {display: 'inline-flex', flexDirection: 'row', gap: '0px'}};
  const secStart = fakeButton({
    text: 'Left',
    parentElement: secParent,
    rect: {left: 0, top: 40, right: 60, bottom: 72, width: 60, height: 32},
    computed: {backgroundColor: 'rgb(240, 240, 240)', borderTopRightRadius: '0px', borderBottomRightRadius: '0px'},
  });
  const secMid = fakeButton({
    text: 'Center',
    parentElement: secParent,
    rect: {left: 60, top: 40, right: 120, bottom: 72, width: 60, height: 32},
    computed: {backgroundColor: 'rgb(240, 240, 240)', borderTopLeftRadius: '0px', borderTopRightRadius: '0px', borderBottomLeftRadius: '0px', borderBottomRightRadius: '0px'},
  });
  const secEnd = fakeButton({
    text: '',
    parentElement: secParent,
    rect: {left: 120, top: 40, right: 150, bottom: 72, width: 30, height: 32},
    computed: {backgroundColor: 'rgb(240, 240, 240)', borderTopLeftRadius: '0px', borderBottomLeftRadius: '0px'},
  });
  secStart.nextElementSibling = secMid;
  secMid.previousElementSibling = secStart;
  secMid.nextElementSibling = secEnd;
  secEnd.previousElementSibling = secMid;

  // Split buttons mounted while a 0px-radius theme is active still detect start/end from flex adjacency.
  const sharpParent = {computed: {display: 'inline-flex', flexDirection: 'row', gap: '0px'}};
  const sharpStart = fakeButton({
    text: 'Install',
    parentElement: sharpParent,
    rect: {left: 0, top: 80, right: 80, bottom: 112, width: 80, height: 32},
    computed: {backgroundColor: 'rgb(17, 17, 17)', borderTopLeftRadius: '0px', borderTopRightRadius: '0px', borderBottomLeftRadius: '0px', borderBottomRightRadius: '0px'},
  });
  const sharpEnd = fakeButton({
    text: '',
    parentElement: sharpParent,
    rect: {left: 80, top: 80, right: 110, bottom: 112, width: 30, height: 32},
    computed: {backgroundColor: 'rgb(17, 17, 17)', borderTopLeftRadius: '0px', borderTopRightRadius: '0px', borderBottomLeftRadius: '0px', borderBottomRightRadius: '0px'},
  });
  sharpStart.nextElementSibling = sharpEnd;
  sharpEnd.previousElementSibling = sharpStart;

  const candidates = [primaryStart, primaryEnd, secStart, secMid, secEnd, sharpStart, sharpEnd];
  const shell = await framed([], {candidates, controls: candidates});
  shell.emit('message', {...appearance('light', {'--dsh-work-raised': 'none'}), source: shell.parent});
  await new Promise(resolve => setTimeout(resolve, 10));

  assert.deepEqual(primaryStart.attributes, {'data-dsh-work-control': 'primary', 'data-dsh-work-join': 'start'});
  assert.deepEqual(primaryEnd.attributes, {'data-dsh-work-control': 'primary', 'data-dsh-work-join': 'end'});
  assert.deepEqual(secStart.attributes, {'data-dsh-work-control': 'button', 'data-dsh-work-join': 'start'});
  assert.deepEqual(secMid.attributes, {'data-dsh-work-control': 'button', 'data-dsh-work-join': 'middle'});
  assert.deepEqual(secEnd.attributes, {'data-dsh-work-control': 'button', 'data-dsh-work-join': 'end'});
  assert.deepEqual(sharpStart.attributes, {'data-dsh-work-control': 'primary', 'data-dsh-work-join': 'start'});
  assert.deepEqual(sharpEnd.attributes, {'data-dsh-work-control': 'primary', 'data-dsh-work-join': 'end'});

  const css = shell.appended.find(node => node.dataset?.dshWork === 'decor').textContent;
  assert.ok(css.includes('[data-dsh-work-control][data-dsh-work-join="start"]'));
  assert.ok(css.includes('[data-dsh-work-control][data-dsh-work-join="end"]'));
  assert.ok(css.includes('[data-dsh-work-control][data-dsh-work-join="middle"]'));
  assert.ok(css.includes('color-mix(in srgb, currentColor 24%, transparent)'));
  assert.ok(css.includes('textarea[data-dsh-work-control="field"]'));

  // Switching back to empty tokens clears both control and join attributes.
  shell.emit('message', {...appearance('light', {}), source: shell.parent});
  await new Promise(resolve => setTimeout(resolve, 10));
  assert.ok(candidates.every(el => !('data-dsh-work-control' in el.attributes) && !('data-dsh-work-join' in el.attributes)));
});

test('triggers sticky header re-measurement when applying a theme', async () => {
  const nudged = [];
  const header = {
    appendChild(node) { nudged.push(node); return node; },
  };
  const headerPart = {closest: selector => selector === 'header' ? header : null};
  const shell = await framed([], {headerParts: [headerPart]});

  shell.emit('message', {...appearance('light', {'--dsh-work-raised': 'none', '--dsw-font-family': 'HarmonyOS Sans, sans-serif'}), source: shell.parent});
  await new Promise(resolve => setTimeout(resolve, 10));

  assert.deepEqual(shell.fontEvents, ['loadingdone']);
  assert.equal(nudged.length, 1);
  assert.equal(nudged[0].nodeType, 8);
  assert.equal(nudged[0].removed, true);
});

test('routes clicked external links according to host link-policy with safe fallbacks', async () => {
  const openedTabs = [];
  let activeTarget = {sessionId: 's1', paneId: 'p1', host: 'dock'};
  const sidebarRight = {
    commandTarget: () => activeTarget,
    openTab: (kind, options) => openedTabs.push({kind, options}),
  };
  const shell = await framed([], {sidebarRight});
  const clickLink = (href, extra = {}) => {
    let prevented = false;
    const anchor = {href, target: '_blank'};
    shell.emitDoc('click', {
      target: {closest: sel => sel === 'a[href]' ? anchor : null},
      preventDefault: () => { prevented = true; },
      ...extra,
    });
    return prevented;
  };

  // Default policy opens in the external browser.
  assert.equal(clickLink('https://example.com/a'), true);
  assert.equal(openedTabs.length, 0);
  assert.deepEqual(shell.externalCalls, ['/__work/external?url=' + encodeURIComponent('https://example.com/a')]);

  // Enabling embedded policy routes anchor clicks to DSH's right-sidebar browser tab.
  shell.emit('message', {origin: SHELL, source: shell.parent, data: {version: 1, type: 'dsh-work/link-policy', target: 'embedded'}});
  assert.equal(clickLink('https://example.com/b'), true);
  assert.deepEqual(openedTabs, [{kind: 'browser', options: {params: {url: 'https://example.com/b'}}}]);
  assert.equal(shell.externalCalls.length, 1);

  // window.open (OAuth login / embedded browser external button) always stays external.
  window.open('https://example.com/oauth', '_blank', 'noopener,noreferrer');
  assert.equal(openedTabs.length, 1);
  assert.equal(shell.externalCalls.at(-1), '/__work/external?url=' + encodeURIComponent('https://example.com/oauth'));

  // Without an active session target, embedded mode falls back to the external browser.
  activeTarget = undefined;
  assert.equal(clickLink('https://example.com/c'), true);
  assert.equal(openedTabs.length, 1);
  assert.equal(shell.externalCalls.at(-1), '/__work/external?url=' + encodeURIComponent('https://example.com/c'));
});
