import {createEffect, createMemo, createSignal, For, onCleanup, Show} from "solid-js";
import {render} from "@solidjs/web";
import {MacPermissionService} from "../../../bindings/github.com/local/dsh-work/internal/desktopclient";
import type {Status as MacPermissionStatus} from "../../../bindings/github.com/local/dsh-work/internal/macpermissions/models";
import {useLocale} from "../../core/reactive/solid";
import {Button} from "../../design-system/primitives/index";
import {
  isDarwinHost,
  MAC_PERMISSION_KINDS,
  MAC_PERMISSION_POLL_INTERVAL_MS,
  macPermissionCopy,
  needsMacPermissionGuide,
  permissionNameKey,
  unavailableCopyKey,
  type MacPermissionKind,
} from "./mac-permission-model";

export interface MacPermissionDialogProps {
  onClose?: () => void;
}

export interface MacPermissionDialogOptions {
  onClose?: () => void;
}

/**
 * The macOS permission guide dialog. It mirrors the permission state of the
 * selected engine, opens the native guide for one permission at a time, and
 * keeps polling while it is open so a granted permission appears immediately.
 */
export function MacPermissionDialog(props: MacPermissionDialogProps) {
  const {t} = useLocale();

  const [status, setStatus] = createSignal<MacPermissionStatus | undefined>(undefined);
  const [requesting, setRequesting] = createSignal(false);
  const [error, setError] = createSignal("");

  let dialogRef: HTMLDialogElement | undefined;
  let dismissed = false;
  let closed = false;
  let refreshing = false;

  function dismissGuide() {
    if (dismissed) return;
    dismissed = true;
    void MacPermissionService.DismissMacPermissionGuide().catch(() => {
      /* The guide closes with the dialog; a failed dismiss needs no recovery. */
    });
  }

  function finish() {
    if (closed) return;
    closed = true;
    dismissGuide();
    props.onClose?.();
  }

  function closeDialog() {
    if (dialogRef?.open) dialogRef.close();
    finish();
  }

  async function refresh() {
    // A slow status read must not queue behind the next tick.
    if (refreshing) return;
    refreshing = true;
    try {
      setStatus(await MacPermissionService.GetMacPermissions());
    } catch {
      /* A transient read failure keeps the guide open; the next poll retries. */
    } finally {
      refreshing = false;
    }
  }

  async function request(kind: MacPermissionKind) {
    if (requesting()) return;
    setRequesting(true);
    setError("");
    try {
      const next = await MacPermissionService.RequestMacPermission(macPermissionCopy(kind, t));
      // For official mode, RequestMacPermission intentionally skips spawning
      // the helper so it stays stopped in System Settings; preserve known flags.
      setStatus((prev) =>
        next.engine === "official" && prev?.engine === "official" && next.supported
          ? {...next, accessibility: prev.accessibility, screenRecording: prev.screenRecording}
          : next,
      );
    } catch {
      setError(t("macPermission.error.request"));
    } finally {
      setRequesting(false);
    }
  }

  createEffect(
    () => undefined,
    () => {
      if (dialogRef && !dialogRef.open) {
        try {
          dialogRef.showModal();
        } catch {
          /* A surface that cannot host a modal keeps the guide closed. */
        }
      }
      void refresh();
      const onFocus = () => void refresh();
      const onVisibility = () => {
        if (!document.hidden) void refresh();
      };
      window.addEventListener("focus", onFocus);
      document.addEventListener("visibilitychange", onVisibility);
      const timer = setInterval(() => {
        // Official mode probes spawn DSH Computer Use.app briefly, so only
        // refresh it on open and focus to keep the helper stopped while the
        // user toggles Screen Recording. Advanced (auv) probes are in-process.
        if (status()?.engine === "official") return;
        void refresh();
      }, MAC_PERMISSION_POLL_INTERVAL_MS);
      return () => {
        clearInterval(timer);
        window.removeEventListener("focus", onFocus);
        document.removeEventListener("visibilitychange", onVisibility);
      };
    },
  );

  onCleanup(dismissGuide);

  const applicationName = () => status()?.application?.name ?? "";
  const permissions = createMemo(() =>
    MAC_PERMISSION_KINDS.map((kind) => ({
      kind,
      nameKey: permissionNameKey(kind),
      granted: kind === "accessibility" ? status()?.accessibility === true : status()?.screenRecording === true,
    })),
  );
  const allGranted = () => permissions().every((item) => item.granted);
  const unavailableMessage = () => {
    const current = status();
    if (!current) return "";
    if (current.unavailable) return t(unavailableCopyKey(current.unavailable) ?? "macPermission.state.unavailable");
    if (!current.supported) return t("macPermission.state.unavailable");
    return "";
  };

  return (
    <dialog
      id="mac-permission-dialog"
      class="mac-permission-dialog"
      ref={dialogRef}
      aria-labelledby="mac-permission-title"
      onClose={finish}
    >
      <header class="dialog-head">
        <h2 id="mac-permission-title">{t("macPermission.title")}</h2>
      </header>

      <p class="mac-permission-description">{t("macPermission.description")}</p>

      <Show when={unavailableMessage()}>
        <p class="mac-permission-unavailable" role="status">
          {unavailableMessage()}
        </p>
      </Show>

      <Show when={!unavailableMessage()}>
        <Show when={applicationName()}>
          <p class="mac-permission-application">
            <span class="mac-permission-application-label">{t("macPermission.application")}</span>
            <strong>{applicationName()}</strong>
          </p>
        </Show>

        <ul class="mac-permission-list">
          <For each={permissions()}>
            {(item) => (
              <li class="mac-permission-item">
                <div class="mac-permission-item-main">
                  <strong>{t(item.nameKey)}</strong>
                  <span
                    id={`mac-permission-state-${item.kind}`}
                    class={item.granted ? "mac-permission-state is-granted" : "mac-permission-state"}
                    role="status"
                  >
                    {t(item.granted ? "macPermission.state.granted" : "macPermission.state.missing")}
                  </span>
                </div>
                <Button
                  id={`mac-permission-grant-${item.kind}`}
                  variant="primary"
                  disabled={requesting() || item.granted}
                  onClick={() => void request(item.kind)}
                >
                  {t("macPermission.grant")}
                </Button>
              </li>
            )}
          </For>
        </ul>
      </Show>

      <Show when={error()}>
        <p class="mac-permission-error" role="alert">
          {error()}
        </p>
      </Show>

      <footer class="mac-permission-actions">
        <Button id="mac-permission-later" variant="quiet" onClick={closeDialog}>
          {t("macPermission.later")}
        </Button>
        <Show when={allGranted()}>
          <Button id="mac-permission-done" variant="primary" onClick={closeDialog}>
            {t("macPermission.done")}
          </Button>
        </Show>
      </footer>
    </dialog>
  );
}

/** Only one guide dialog exists at a time; a second opener reuses it. */
let activeDialogClose: (() => void) | undefined;

/**
 * Opens the permission guide as a modal dialog and returns a function that
 * closes it again.
 */
export function openMacPermissionDialog(options?: MacPermissionDialogOptions): () => void {
  if (activeDialogClose) return activeDialogClose;

  const host = document.createElement("div");
  host.className = "mac-permission-host";
  document.body.append(host);

  let dispose: (() => void) | undefined;
  let closed = false;

  const close = () => {
    if (closed) return;
    closed = true;
    activeDialogClose = undefined;
    dispose?.();
    host.remove();
    options?.onClose?.();
  };

  activeDialogClose = close;
  dispose = render(() => <MacPermissionDialog onClose={close} />, host);

  return () => {
    if (closed) return;
    closed = true;
    activeDialogClose = undefined;
    dispose?.();
    host.remove();
  };
}

/**
 * Checks macOS permission state first and opens the modal only when running on
 * macOS and at least one required permission is still missing. Resolves once
 * the user closes the dialog (or immediately when no guide is needed).
 */
export async function openMacPermissionDialogIfNeeded(options?: MacPermissionDialogOptions): Promise<void> {
  if (!isDarwinHost()) return;
  let current: MacPermissionStatus | undefined;
  try {
    current = await MacPermissionService.GetMacPermissions();
  } catch {
    return;
  }
  if (!needsMacPermissionGuide(current)) {
    options?.onClose?.();
    return;
  }
  await new Promise<void>((resolve) => {
    openMacPermissionDialog({
      onClose: () => {
        options?.onClose?.();
        resolve();
      },
    });
  });
}
