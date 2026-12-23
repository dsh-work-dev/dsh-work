import assert from "node:assert/strict";
import test from "node:test";

import {hasTranslationInEveryLocale} from "../src/i18n";
import {parseAnswerApprovalCommand, parseFrameMessage} from "../src/shell-frame";
import {buildMenus, formatKeys, stepItem, windowKeyAction, type Menu, type MenuItem, type MenuState} from "../src/shell-menu-model";

const t = (key: string) => key;
const state = (overrides: Partial<MenuState> = {}): MenuState => ({
  lifecycle: "Ready", busy: false, pet: {ready: true, visible: false}, updatePhase: "idle", window: {fullscreen: false, zoom: 1}, framed: true, dsh: null, ...overrides,
});
const item = (menus: Menu[], key: string) => menus.flatMap(menu => menu.items).find(entry => entry.type === "item" && entry.key === key) as MenuItem;

const keysOf = (menu: Menu) => menu.items.map(entry => entry.type === "item" ? entry.key : "-");

test("menus follow the 文件／视图／设置／帮助 layout", () => {
  const menus = buildMenus(state(), t);
  assert.deepEqual(menus.map(menu => menu.id), ["file", "view", "settings", "help"]);
  assert.deepEqual(menus.map(keysOf), [
    ["session.new", "session.search", "workspace.add", "-", "terminal.new", "browser.new", "-", "refresh", "restart", "-", "closeWindow", "quit"],
    ["settings.overview", "-", "sidebar.left.toggle", "sidebar.right.toggle", "-", "zoomIn", "zoomOut", "zoomReset", "fullscreen", "-", "appearance.system", "appearance.light", "appearance.dark", "-", "showPet"],
    ["settings.settings", "-", "settings.open"],
    ["docs", "shortcuts.open", "quickStart", "-", "feedbackDesktop", "feedbackDsh", "-", "logs", "copyDiagnostics", "devtools", "-", "update", "about"],
  ]);
});

test("full screen shows its state and zoom stops at actual size", () => {
  const actual = buildMenus(state(), t);
  assert.equal(item(actual, "fullscreen").checked, false);
  assert.equal(item(actual, "zoomIn").enabled, true);
  assert.equal(item(actual, "zoomOut").enabled, false);
  assert.equal(item(actual, "zoomReset").enabled, false);
  const zoomed = buildMenus(state({window: {fullscreen: true, zoom: 1.1}}), t);
  assert.equal(item(zoomed, "fullscreen").checked, true);
  assert.equal(item(zoomed, "zoomOut").enabled, true);
  assert.equal(item(zoomed, "zoomReset").enabled, true);
});

test("refresh needs a loaded DSH document", () => {
  assert.equal(item(buildMenus(state(), t), "refresh").enabled, true);
  assert.equal(item(buildMenus(state({framed: false}), t), "refresh").enabled, false);
});

test("host items follow the native menu availability rules", () => {
  const ready = buildMenus(state(), t);
  assert.equal(item(ready, "restart").enabled, true);
  assert.equal(item(ready, "quit").enabled, true);
  const starting = buildMenus(state({lifecycle: "Starting"}), t);
  assert.equal(item(starting, "restart").enabled, false);
  assert.equal(item(starting, "quit").enabled, true);
  const stopping = buildMenus(state({lifecycle: "Stopping"}), t);
  assert.equal(item(stopping, "quit").enabled, false);
  const busy = buildMenus(state({busy: true}), t);
  for (const key of ["restart", "quit", "showPet"]) assert.equal(item(busy, key).enabled, false, key);
  assert.equal(item(busy, "closeWindow").enabled, true);
  assert.equal(item(busy, "settings.settings").enabled, true);
});

test("pet item mirrors selection and visibility", () => {
  assert.equal(item(buildMenus(state({pet: {ready: false, visible: false}}), t), "showPet").enabled, false);
  const visible = item(buildMenus(state({pet: {ready: true, visible: true}}), t), "showPet");
  assert.equal(visible.enabled, true);
  assert.equal(visible.checked, true);
});

test("DSH items wait for the catalog and show the current binding", () => {
  assert.equal(item(buildMenus(state(), t), "session.new").enabled, false);
  const dsh = new Map([
    ["session.new", {id: "session.new", keys: ["Ctrl", "Alt", "N"], state: "ready" as const}],
    ["terminal.new", {id: "terminal.new", keys: [], state: "unbound" as const}],
    ["browser.new", {id: "browser.new", keys: ["Ctrl", "K"], state: "unavailable" as const}],
  ]);
  const menus = buildMenus(state({dsh}), t);
  const created = item(menus, "session.new");
  assert.equal(created.enabled, true);
  assert.deepEqual(created.keys, ["Ctrl", "Alt", "N"]);
  assert.equal(created.label, "shell.command.session.new");
  const unbound = item(menus, "terminal.new");
  assert.equal(unbound.enabled, false);
  assert.equal(unbound.hint, "shell.menu.unbound");
  const unavailable = item(menus, "browser.new");
  assert.equal(unavailable.enabled, false);
  assert.equal(unavailable.keys, undefined);
  assert.equal(unavailable.hint, "shell.menu.unavailable");
  assert.equal(item(menus, "workspace.add").enabled, false);
});

test("left sidebar menu check follows the reported DSH state", () => {
  const dsh = new Map([['sidebar.left.toggle', {id: 'sidebar.left.toggle', keys: [], state: 'ready' as const}]]);
  assert.equal(item(buildMenus(state({dsh, sidebarLeftOpen: true}), t), 'sidebar.left.toggle').checked, true);
  assert.equal(item(buildMenus(state({dsh, sidebarLeftOpen: false}), t), 'sidebar.left.toggle').checked, false);
  assert.equal(item(buildMenus(state({dsh}), t), 'sidebar.left.toggle').checked, undefined);
});
test("window items show the keys the shell handles", () => {
  const menus = buildMenus(state({window: {fullscreen: false, zoom: 1.2}}), t);
  assert.equal(formatKeys(item(menus, "zoomIn").keys), "Ctrl+=");
  assert.equal(formatKeys(item(menus, "zoomOut").keys), "Ctrl+-");
  assert.equal(formatKeys(item(menus, "zoomReset").keys), "Ctrl+0");
  assert.equal(formatKeys(item(menus, "fullscreen").keys), "F11");
  assert.equal(formatKeys(item(menus, "settings.settings").keys), "Ctrl+,");

  const macMenus = buildMenus(state({platform: "darwin", window: {fullscreen: false, zoom: 1.2}, appearanceMode: "dark"}), t);
  assert.equal(formatKeys(item(macMenus, "zoomIn").keys), "⌘=");
  assert.equal(formatKeys(item(macMenus, "zoomOut").keys), "⌘-");
  assert.equal(formatKeys(item(macMenus, "zoomReset").keys), "⌘0");
  assert.equal(formatKeys(item(macMenus, "fullscreen").keys), "⌃⌘F");
  assert.equal(formatKeys(item(macMenus, "settings.settings").keys), "⌘,");
  assert.equal(item(macMenus, "appearance.dark").checked, true);
  assert.equal(item(macMenus, "appearance.light").checked, false);
});

test("window keys map to window actions", () => {
  const key = (init: Partial<KeyboardEventInit> & {code: string}) => windowKeyAction({ctrlKey: false, altKey: false, shiftKey: false, metaKey: false, ...init});
  assert.equal(key({code: "Equal", ctrlKey: true}), "zoom-in");
  assert.equal(key({code: "Equal", ctrlKey: true, shiftKey: true}), "zoom-in");
  assert.equal(key({code: "NumpadAdd", ctrlKey: true}), "zoom-in");
  assert.equal(key({code: "Minus", ctrlKey: true}), "zoom-out");
  assert.equal(key({code: "Numpad0", ctrlKey: true}), "zoom-reset");
  assert.equal(key({code: "F11"}), "fullscreen");
  assert.equal(key({code: "F11", shiftKey: true}), undefined);
  assert.equal(key({code: "Equal", ctrlKey: true, altKey: true}), undefined);
  assert.equal(key({code: "Minus", ctrlKey: true, shiftKey: true}), undefined);
  assert.equal(key({code: "KeyN", ctrlKey: true}), undefined);
});

test("help reflects the update phase", () => {
  assert.equal(item(buildMenus(state({updatePhase: "available"}), t), "update").label, "shell.menu.updateDownload");
  const ready = buildMenus(state({updatePhase: "ready"}), t);
  assert.equal(ready.find(menu => menu.id === "help")?.badge, true);
  assert.equal(item(ready, "update").label, "shell.menu.updateAvailable");
  assert.equal(item(buildMenus(state({updatePhase: "downloading"}), t), "update").label, "shell.menu.updating");
  assert.equal(item(buildMenus(state({updatePhase: "error"}), t), "update").label, "shell.menu.checkUpdates");
});

test("keyboard steps skip separators and wrap", () => {
  const items = buildMenus(state(), t)[0].items;
  assert.equal(items[3].type, "separator");
  assert.equal(stepItem(items, 2, 1), 4);
  assert.equal(stepItem(items, 4, -1), 2);
  assert.equal(stepItem(items, items.length - 1, 1), 0);
  assert.equal(stepItem(items, -1, 1), 0);
});

test("every shell menu label is translated in every locale", () => {
  const keys = [
    "shell.menu.bar", "shell.menu.unbound", "shell.menu.unavailable", "shell.menu.updateAvailable", "shell.menu.updateDownload", "shell.menu.updating",
    "shell.toast.commandFailed", "shell.toast.diagnosticsCopied", "shell.toast.diagnosticsFailed",
    "shell.toast.exportSaved", "shell.toast.exportFailed",
    "shell.toast.signOutPending", "shell.toast.signedOut", "shell.toast.signOutFailed",
    ...buildMenus(state(), t).flatMap(menu => [menu.label, ...menu.items.flatMap(entry => entry.type === "item" ? [entry.label] : [])])
      .filter(key => !key.startsWith("manager.")),
    "shell.window.minimise", "shell.window.maximise", "shell.window.restore", "shell.window.close",
  ];
  for (const key of keys) assert.equal(hasTranslationInEveryLocale(key), true, key);
});

test("frame catalog keeps only menu commands with well-formed entries", () => {
  const parsed = parseFrameMessage({version: 1, type: "dsh-work/catalog", commands: [
    {id: "session.new", keys: ["Ctrl", "N"], state: "ready"},
    {id: "plugin.private", keys: [], state: "ready"},
    {id: "terminal.new", keys: "Ctrl+T", state: "ready"},
    {id: "browser.new", keys: [], state: "running"},
  ]});
  assert.equal(parsed?.type, "catalog");
  assert.deepEqual(Array.from((parsed as {commands: Map<string, unknown>}).commands.keys()), ["session.new"]);
});

test("frame messages are rejected unless they match a known shape", () => {
  assert.equal(parseFrameMessage(null), null);
  assert.equal(parseFrameMessage({type: "dsh-work/command", id: "session.new"}), null);
  assert.equal(parseFrameMessage({type: "dsh-work/menu-key", key: "Tab"}), null);
  assert.deepEqual(parseFrameMessage({version: 1, type: "dsh-work/menu-key", key: "F10"}), {type: "menu-key"});
  assert.deepEqual(parseFrameMessage({type: "dsh-work/modal-mask", active: true, background: "rgb(1, 2, 3)", blur: "blur(4px)"}), {type: "modal-mask", active: true, background: "rgb(1, 2, 3)", blur: "blur(4px)"});
  assert.deepEqual(parseFrameMessage({type: "dsh-work/command-result", id: "session.new", handled: false}), {type: "command-result", id: "session.new", handled: false});
  assert.equal(parseFrameMessage({type: "dsh-work/command-result", id: "plugin.private", handled: false}), null);
  assert.deepEqual(parseFrameMessage({type: "dsh-work/window-key", action: "zoom-in"}), {type: "window-key", action: "zoom-in"});
  assert.deepEqual(parseFrameMessage({type: "dsh-work/sidebar-state", open: false}), {type: "sidebar-state", open: false});
  assert.deepEqual(parseFrameMessage({type: "dsh-work/component-ready", id: "pet"}), {type: "component-ready", id: "pet"});
  assert.equal(parseFrameMessage({type: "dsh-work/component-ready", id: "plugin.private"}), null);
  assert.deepEqual(parseFrameMessage({type: "dsh-work/open-session-result", id: "42", error: ""}), {type: "open-session-result", id: "42", error: ""});
  assert.deepEqual(parseFrameMessage({type: "dsh-work/open-session-result", id: "43", error: "Conversation is unavailable"}), {type: "open-session-result", id: "43", error: "Conversation is unavailable"});
  assert.equal(parseFrameMessage({type: "dsh-work/open-session-result", id: "", error: ""}), null);
  assert.equal(parseFrameMessage({type: "dsh-work/open-session-result", id: "44", error: 1}), null);
  assert.equal(parseFrameMessage({type: "dsh-work/sidebar-state", open: "false"}), null);
  assert.equal(parseFrameMessage({type: "dsh-work/window-key", action: "close"}), null);
  assert.deepEqual(parseFrameMessage({type: "dsh-work/export-result", result: "saved"}), {type: "export-result", result: "saved"});
  assert.deepEqual(parseFrameMessage({type: "dsh-work/export-result", result: "error"}), {type: "export-result", result: "error"});
  assert.deepEqual(parseFrameMessage({type: "dsh-work/export-result", result: "cancelled"}), {type: "export-result", result: "cancelled"});
  assert.equal(parseFrameMessage({type: "dsh-work/export-result", result: "done"}), null);
  assert.deepEqual(parseFrameMessage({type: "dsh-work/account-signout", state: "pending"}), {type: "account-signout", state: "pending"});
  assert.deepEqual(parseFrameMessage({type: "dsh-work/account-signout", state: "error"}), {type: "account-signout", state: "error"});
  assert.equal(parseFrameMessage({type: "dsh-work/account-signout", state: "maybe"}), null);
});

test("answer-approval fields are validated before forwarding to the frame", () => {
  const command = {instance: "page-1", sessionId: "session-1", key: "approval:1", outcome: "allowed-once"};
  assert.deepEqual(parseAnswerApprovalCommand(command), command);
  assert.deepEqual(parseAnswerApprovalCommand({...command, outcome: "rejected"}), {...command, outcome: "rejected"});
  for (const invalid of [
    {...command, instance: ""}, {...command, instance: 1},
    {...command, sessionId: ""}, {...command, sessionId: 1},
    {...command, key: ""}, {...command, key: 1},
    {...command, outcome: "allow"}, {...command, outcome: ""},
    Object.fromEntries(Object.entries(command).filter(([key]) => key !== "key")),
    null, "approval",
  ]) assert.equal(parseAnswerApprovalCommand(invalid), null);
});

test("pending-interaction frame messages validate their version, fields, and bounded strings", () => {
  const report = {
    version: 1, type: "dsh-work/interaction", instance: "page-1", sessionId: "session-1",
    kind: "approval", key: "approval:1", toolName: "shell.exec", current: "session-2", visible: true,
  };
  assert.deepEqual(parseFrameMessage(report), {type: "interaction", report: {
    instance: "page-1", sessionId: "session-1", kind: "approval", key: "approval:1",
    toolName: "shell.exec", current: "session-2", visible: true,
  }});
  assert.deepEqual(parseFrameMessage({version: 1, type: "dsh-work/interaction-reset", instance: "page-1"}), {type: "interaction-reset", instance: "page-1"});
  assert.notEqual(parseFrameMessage({...report, current: "界".repeat(256)}), null);
  assert.notEqual(parseFrameMessage({...report, sessionId: "", kind: "", key: ""}), null);

  for (const invalid of [
    {...report, version: 2},
    {...report, instance: ""},
    {...report, instance: 1},
    {...report, instance: "i".repeat(257)},
    {...report, sessionId: "s".repeat(257)},
    {...report, kind: "completion"},
    {...report, kind: "question", key: ""},
    {...report, key: "k".repeat(257)},
    {...report, toolName: "t".repeat(121)},
    {...report, current: "c".repeat(257)},
    {...report, current: undefined},
    {...report, visible: "true"},
    Object.fromEntries(Object.entries(report).filter(([key]) => key !== "kind")),
    {version: 1, type: "dsh-work/interaction-reset"},
    {version: 1, type: "dsh-work/interaction-reset", instance: ""},
    {version: 1, type: "dsh-work/interaction-reset", instance: "i".repeat(257)},
  ]) assert.equal(parseFrameMessage(invalid), null);
});

test("shortcut keys render as DSH shows them, without extra separators", () => {
  assert.equal(formatKeys(["Ctrl", "+", "Alt", "+", "B"]), "Ctrl+Alt+B");
  assert.equal(formatKeys(["Ctrl", "+", "/"]), "Ctrl+/");
  assert.equal(formatKeys(["⌃", "⌥", "N"]), "⌃⌥N");
  assert.equal(formatKeys(undefined), "");
});
