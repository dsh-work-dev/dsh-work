// Pure helpers for the macOS permission guide.
//
// The guide copy travels to a native panel as plain sentences, so the wire
// contract lives here where it can be checked without a browser.

export type MacPermissionKind = "accessibility" | "screenRecording";

export type Translate = (key: string, params?: Record<string, string | number>) => string;

export interface MacPermissionCopy {
  kind: string;
  instruction: string;
  backLabel: string;
  finderLabel: string;
  unavailableMessage: string;
  settingsMessage: string;
  pollIntervalMs: number;
}

/** The dialog and the native panel poll on the same cadence. */
export const MAC_PERMISSION_POLL_INTERVAL_MS = 1000;

export const MAC_PERMISSION_KINDS: readonly MacPermissionKind[] = ["accessibility", "screenRecording"];

/** Returns true only when the host shell is running on macOS. */
export function isDarwinHost(): boolean {
  if (typeof document !== "undefined") {
    const platform = document.documentElement?.dataset?.platform;
    if (platform === "darwin") return true;
    if (platform && platform !== "darwin") return false;
  }
  if (typeof navigator !== "undefined") {
    return /Mac/i.test(navigator.platform || navigator.userAgent);
  }
  return false;
}

/** Returns true when macOS permissions are supported/applicable and at least one is missing. */
export function needsMacPermissionGuide(
  status: {supported?: boolean; accessibility?: boolean; screenRecording?: boolean; unavailable?: string} | undefined,
): boolean {
  if (!status || status.unavailable === "unsupported-platform") return false;
  if (!status.supported) return Boolean(status.unavailable);
  return !(status.accessibility === true && status.screenRecording === true);
}

/** Every unavailable code the backend reports, mapped to the copy that explains it. */
const UNAVAILABLE_COPY_KEYS: Record<string, string> = {
  "unsupported-platform": "macPermission.state.unsupportedPlatform",
  "helper-unavailable": "macPermission.state.helperUnavailable",
  "application-unavailable": "macPermission.state.applicationUnavailable",
  "settings-unavailable": "macPermission.state.settingsUnavailable",
  "guide-failed": "macPermission.state.guideFailed",
};

/** Maps a backend unavailable code to its copy key; unknown codes never reach the UI. */
export function unavailableCopyKey(code: string | undefined): string | undefined {
  if (!code) return undefined;
  return UNAVAILABLE_COPY_KEYS[code];
}

export function permissionNameKey(kind: MacPermissionKind): string {
  return kind === "accessibility" ? "macPermission.accessibility" : "macPermission.screenRecording";
}

/**
 * Builds the guide copy for one permission. The instruction keeps the literal
 * {application} placeholder because the native panel substitutes the
 * application name itself.
 */
export function macPermissionCopy(kind: MacPermissionKind, t: Translate): MacPermissionCopy {
  return {
    kind,
    instruction: t(`macPermission.instruction.${kind}`),
    backLabel: t("macPermission.back"),
    finderLabel: t("macPermission.finder"),
    unavailableMessage: t(`macPermission.unavailable.${kind}`),
    settingsMessage: t("macPermission.settings", {permission: t(permissionNameKey(kind))}),
    pollIntervalMs: MAC_PERMISSION_POLL_INTERVAL_MS,
  };
}
