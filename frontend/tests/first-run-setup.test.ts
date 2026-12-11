import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
import test from "node:test";
import {
  defaultSetupAddonSelections,
  resolveSetupAddonVisibility,
  shouldShowQuickStart,
  type QuickStartStateInput,
} from "../src/first-run-setup";
import type {Capabilities} from "../src/core/capabilities";
import {
  macPermissionCopy,
  needsMacPermissionGuide,
  unavailableCopyKey,
} from "../src/features/permissions/mac-permission-model";

function capabilitiesWithBrowser(available: boolean, reason = ""): Capabilities {
  return {
    runtimeInstall: {available: true},
    embeddedBrowser: {available, reason},
    externalBrowser: {available: true},
    computerControl: {available: true},
    pet: {available: true},
    notifications: {available: true},
  };
}

test("post-startup Quick Start overlay is shown only when framed, incomplete, and not dismissed", () => {
  const cases: Array<{name: string; input: QuickStartStateInput; expected: boolean}> = [
    {
      name: "first-run after startup framed",
      input: {framed: true, quickStartCompleted: false, dismissed: false},
      expected: true,
    },
    {
      name: "before worker frame is ready",
      input: {framed: false, quickStartCompleted: false, dismissed: false},
      expected: false,
    },
    {
      name: "returning user with quickStartCompleted=true",
      input: {framed: true, quickStartCompleted: true, dismissed: false},
      expected: false,
    },
    {
      name: "dismissed in current session",
      input: {framed: true, quickStartCompleted: false, dismissed: true},
      expected: false,
    },
  ];
  for (const tc of cases) {
    assert.equal(shouldShowQuickStart(tc.input), tc.expected, tc.name);
  }
});

test("optional add-on visibility follows capabilities and computer control selection", () => {
  const selections = defaultSetupAddonSelections();
  assert.deepEqual(selections, {
    embeddedBrowser: false,
    computerControl: false,
    computerMode: "official",
    desktopPet: false,
  });

  assert.deepEqual(resolveSetupAddonVisibility(undefined, selections), {
    showEmbeddedBrowser: false,
    showComputerModes: false,
  });

  assert.deepEqual(resolveSetupAddonVisibility(capabilitiesWithBrowser(true), selections), {
    showEmbeddedBrowser: false,
    showComputerModes: false,
  });

  assert.deepEqual(resolveSetupAddonVisibility(capabilitiesWithBrowser(false, "PLATFORM_UNSUPPORTED"), selections), {
    showEmbeddedBrowser: false,
    showComputerModes: false,
  });

  assert.deepEqual(resolveSetupAddonVisibility(capabilitiesWithBrowser(false, "CEF_INSTALL_MISSING"), selections), {
    showEmbeddedBrowser: true,
    showComputerModes: false,
  });

  const withComputer = {...selections, computerControl: true, computerMode: "auv" as const, desktopPet: true};
  assert.deepEqual(resolveSetupAddonVisibility(capabilitiesWithBrowser(false, "CEF_INSTALL_MISSING"), withComputer), {
    showEmbeddedBrowser: true,
    showComputerModes: true,
  });
});

test("macOS permission guide keeps the native panel contract", () => {
  const catalog = JSON.parse(
    readFileSync(new URL("../src/core/i18n/locales/en.json", import.meta.url), "utf8"),
  ) as Record<string, string>;
  const t = (key: string, params?: Record<string, string | number>) => {
    const template = catalog[key] ?? key;
    if (!params) return template;
    return template.replace(/\{([a-zA-Z0-9_]+)\}/g, (match, name) =>
      Object.prototype.hasOwnProperty.call(params, name) ? String(params[name]) : match,
    );
  };

  for (const kind of ["accessibility", "screenRecording"] as const) {
    const copy = macPermissionCopy(kind, t);
    assert.equal(copy.kind, kind);
    assert.equal(copy.pollIntervalMs, 1000);
    assert.ok(
      copy.instruction.includes("{application}"),
      `${kind} instruction must keep the {application} placeholder for the native panel`,
    );
    assert.ok(
      !copy.settingsMessage.includes("{permission}"),
      `${kind} settings message must interpolate the permission name`,
    );
    assert.ok(
      copy.settingsMessage.includes(
        t(kind === "accessibility" ? "macPermission.accessibility" : "macPermission.screenRecording"),
      ),
      `${kind} settings message must name the permission`,
    );
    for (const value of [copy.instruction, copy.backLabel, copy.finderLabel, copy.unavailableMessage, copy.settingsMessage]) {
      assert.ok(value.trim().length > 0, `${kind} guide copy must not be empty`);
    }
  }

  for (const code of [
    "unsupported-platform",
    "helper-unavailable",
    "application-unavailable",
    "settings-unavailable",
    "guide-failed",
  ]) {
    const key = unavailableCopyKey(code);
    assert.ok(key, `${code} must map to a copy key`);
    assert.notEqual(key, code, `${code} must never reach the UI as a raw code`);
    assert.ok(t(key).trim().length > 0, `${code} copy must not be empty`);
  }
  assert.equal(unavailableCopyKey("unknown-code"), undefined);
  assert.equal(unavailableCopyKey(undefined), undefined);

  assert.equal(needsMacPermissionGuide(undefined), false);
  assert.equal(needsMacPermissionGuide({supported: false, unavailable: "unsupported-platform"}), false);
  assert.equal(needsMacPermissionGuide({supported: true, accessibility: true, screenRecording: true}), false);
  assert.equal(needsMacPermissionGuide({supported: true, accessibility: true, screenRecording: false}), true);
  assert.equal(needsMacPermissionGuide({supported: true, accessibility: false, screenRecording: true}), true);
  assert.equal(needsMacPermissionGuide({supported: false, unavailable: "helper-unavailable"}), true);
});

test("trilingual setup and engine copy have 100% key parity and zero banned internal terms", () => {
  const locales = ["en", "zh-CN", "ja-JP"].map((lang) => ({
    lang,
    catalog: JSON.parse(readFileSync(new URL(`../src/core/i18n/locales/${lang}.json`, import.meta.url), "utf8")) as Record<string, string>,
  }));

  const enKeys = Object.keys(locales[0].catalog).filter(
    (k) =>
      k.startsWith("setup.") ||
      k.startsWith("components.engine.") ||
      k.startsWith("macPermission.") ||
      k === "components.officialCapabilities",
  );
  assert.ok(enKeys.length >= 20, "expected setup and engine locale keys");
  assert.ok(enKeys.includes("setup.skip"), "expected setup.skip");
  assert.ok(enKeys.includes("setup.applying"), "expected setup.applying");
  assert.ok(enKeys.includes("macPermission.instruction.accessibility"), "expected macPermission.instruction.accessibility");

  const banned = [/\bCEF_INSTALL_MISSING\b/i, /\bdsh-cua-bundle\b/i, /\bcua-driver\b/i, /\bauv\b/i];

  for (const {lang, catalog} of locales) {
    const langKeys = Object.keys(catalog).filter(
      (k) =>
        k.startsWith("setup.") ||
        k.startsWith("components.engine.") ||
        k.startsWith("macPermission.") ||
        k === "components.officialCapabilities",
    );
    assert.deepEqual(langKeys.sort(), [...enKeys].sort(), `${lang} key set mismatch`);
    for (const key of enKeys) {
      assert.equal(typeof catalog[key], "string", `${lang} missing ${key}`);
      assert.ok(catalog[key].trim().length > 0, `${lang} empty ${key}`);
      for (const pattern of banned) {
        assert.equal(pattern.test(catalog[key]), false, `${lang} ${key} contains banned internal term: ${catalog[key]}`);
      }
    }
  }
});
