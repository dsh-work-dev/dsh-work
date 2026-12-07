import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
import test from "node:test";
import {
  defaultSetupAddonSelections,
  resolveSetupAddonVisibility,
  shouldShowFirstRunSetup,
  type FirstRunSetupStateInput,
} from "../src/first-run-setup";
import type {Capabilities} from "../src/core/capabilities";

function baseInput(overrides: Partial<FirstRunSetupStateInput> = {}): FirstRunSetupStateInput {
  return {
    snapshot: {configured: undefined, current: undefined, knownGood: undefined},
    status: {error: {code: "PROFILE_REQUIRED", summary: "Profile required", retryable: true, effectOccurred: false, correlationId: "test"}},
    customizeMode: false,
    active: false,
    busy: false,
    connectionFailed: false,
    ...overrides,
  };
}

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

test("first-run setup is shown only for unconfigured fresh startup", () => {
  const ctx = {
    runtimeId: "dsh-1",
    node: {kind: "system" as never},
    profile: {dataDirectoryId: "dsh-work", name: "dsh-work"},
  };
  const cases: Array<{name: string; input: FirstRunSetupStateInput; expected: boolean}> = [
    {name: "fresh unconfigured", input: baseInput(), expected: true},
    {name: "missing snapshot", input: baseInput({snapshot: undefined}), expected: false},
    {name: "configured returning user", input: baseInput({snapshot: {configured: ctx}}), expected: false},
    {name: "running current context", input: baseInput({snapshot: {current: ctx}}), expected: false},
    {name: "known-good recovery context", input: baseInput({snapshot: {knownGood: ctx}}), expected: false},
    {name: "non-profile error", input: baseInput({status: {error: {code: "DSH_READINESS_TIMEOUT", summary: "Timeout", retryable: true, effectOccurred: true, correlationId: "test"}}}), expected: false},
    {name: "no error", input: baseInput({status: {}}), expected: false},
    {name: "customize mode enabled", input: baseInput({customizeMode: true}), expected: false},
    {name: "active startup", input: baseInput({active: true}), expected: false},
    {name: "busy action", input: baseInput({busy: true}), expected: false},
    {name: "connection failed", input: baseInput({connectionFailed: true}), expected: false},
  ];
  for (const tc of cases) {
    assert.equal(shouldShowFirstRunSetup(tc.input), tc.expected, tc.name);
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

test("trilingual setup and engine copy have 100% key parity and zero banned internal terms", () => {
  const locales = ["en", "zh-CN", "ja-JP"].map((lang) => ({
    lang,
    catalog: JSON.parse(readFileSync(new URL(`../src/core/i18n/locales/${lang}.json`, import.meta.url), "utf8")) as Record<string, string>,
  }));

  const enKeys = Object.keys(locales[0].catalog).filter((k) => k.startsWith("setup.") || k.startsWith("components.engine.") || k === "components.officialCapabilities");
  assert.ok(enKeys.length >= 20, "expected setup and engine locale keys");

  const banned = [/\bCEF_INSTALL_MISSING\b/i, /\bdsh-cua-bundle\b/i, /\bcua-driver\b/i, /\bauv\b/i];

  for (const {lang, catalog} of locales) {
    for (const key of enKeys) {
      assert.equal(typeof catalog[key], "string", `${lang} missing ${key}`);
      assert.ok(catalog[key].trim().length > 0, `${lang} empty ${key}`);
      for (const pattern of banned) {
        assert.equal(pattern.test(catalog[key]), false, `${lang} ${key} contains banned internal term: ${catalog[key]}`);
      }
    }
  }
});
