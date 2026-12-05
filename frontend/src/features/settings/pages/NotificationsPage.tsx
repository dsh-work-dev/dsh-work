import {Events} from "@wailsio/runtime";
import {createEffect, createSignal, Show} from "solid-js";
import {SettingsService} from "../../../../bindings/github.com/local/dsh-work/internal/desktopclient";
import type {Values} from "../../../../bindings/github.com/local/dsh-work/internal/settings";
import {useCapabilities, useLocale} from "../../../core/reactive/solid";
import {Button, SettingRow, SettingsGroup, SwitchControl} from "../../../design-system/primitives/index";
import {CapabilityNotice} from "../CapabilityNotice";

type NotificationPreferenceKey = "enabled" | "completed" | "interactionRequired" | "errors" | "lifecycle";

interface NotificationState {
  enabled: boolean;
  completed: boolean;
  interactionRequired: boolean;
  errors: boolean;
  lifecycle: boolean;
}

function settingsErrorMessage(error: unknown, fallback: string): string {
  let message = "";
  if (error instanceof Error) {
    message = error.message;
  } else if (typeof error === "string") {
    message = error;
  } else if (typeof error === "object" && error !== null && "message" in error && typeof error.message === "string") {
    message = error.message;
  }
  message = message.replace(/[\r\n]+/g, " ").trim();
  return message.length > 0 && message.length <= 240 ? message : fallback;
}

export interface NotificationsPageProps {
  onRegisterRefresh?: (refresh: () => Promise<boolean>) => void;
}

export function NotificationsPage(props: NotificationsPageProps) {
  const {t} = useLocale();
  const capabilities = useCapabilities();
  const [loaded, setLoaded] = createSignal(false);
  const [loading, setLoading] = createSignal(true);
  const [loadFailed, setLoadFailed] = createSignal(false);
  const [busy, setBusy] = createSignal(false);
  const [feedback, setFeedback] = createSignal("");
  const [prefs, setPrefs] = createSignal<NotificationState>({
    enabled: false,
    completed: false,
    interactionRequired: false,
    errors: false,
    lifecycle: false,
  });

  const hostUnavailable = () => capabilities()?.notifications.available === false;

  function applyValues(values: Values) {
    const n = values.notifications;
    setPrefs({
      enabled: n.enabled,
      completed: n.completed,
      interactionRequired: n.interactionRequired,
      errors: n.errors,
      lifecycle: n.lifecycle,
    });
    setLoaded(true);
    setLoadFailed(false);
    setLoading(false);
  }

  async function refresh(): Promise<boolean> {
    setLoading(true);
    try {
      applyValues(await SettingsService.GetSettings());
      setFeedback("");
      return true;
    } catch (error) {
      setLoading(false);
      setLoadFailed(true);
      setFeedback(settingsErrorMessage(error, t("error.loadSettings")));
      console.error("Could not read dsh-work notification settings", error);
      return false;
    }
  }

  createEffect(
    () => undefined,
    () => {
      props.onRegisterRefresh?.(refresh);
      const off = Events.On("notification-failure", () => {
        setFeedback(t("error.notificationsUnavailable"));
      });
      return () => off();
    },
  );

  async function toggle(key: NotificationPreferenceKey, next: boolean) {
    if (busy() || hostUnavailable()) return;
    const previous = prefs();
    setPrefs({...previous, [key]: next});
    setBusy(true);
    try {
      applyValues(await SettingsService.SetNotificationPreference(key, next));
      setFeedback("");
    } catch (error) {
      setPrefs(previous);
      setFeedback(settingsErrorMessage(error, t("error.saveSettings")));
      console.error("Could not update dsh-work notification settings", error);
    } finally {
      setBusy(false);
    }
  }

  const nestedDisabled = () => busy() || hostUnavailable() || !prefs().enabled;

  return (
    <>
      <CapabilityNotice capability="notifications" />

      <Show when={loaded()}>
        <SettingsGroup class="settings-list">
          <SettingRow
            title={t("notifications.desktop")}
            detail={t("notifications.desktopDetail")}
            trail={
              <SwitchControl
                id="settings-notifications-enabled"
                checked={prefs().enabled}
                disabled={busy() || hostUnavailable()}
                ariaLabel={t("notifications.desktop")}
                onChange={(checked) => void toggle("enabled", checked)}
              />
            }
          />
          <SettingRow
            nested
            title={t("notifications.completed")}
            detail={t("notifications.completedDetail")}
            trail={
              <SwitchControl
                id="settings-notifications-completed"
                checked={prefs().completed}
                disabled={nestedDisabled()}
                ariaLabel={t("notifications.completed")}
                onChange={(checked) => void toggle("completed", checked)}
              />
            }
          />
          <SettingRow
            nested
            title={t("notifications.interactionRequired")}
            detail={t("notifications.interactionRequiredDetail")}
            trail={
              <SwitchControl
                id="settings-notifications-interaction-required"
                checked={prefs().interactionRequired}
                disabled={nestedDisabled()}
                ariaLabel={t("notifications.interactionRequired")}
                onChange={(checked) => void toggle("interactionRequired", checked)}
              />
            }
          />
          <SettingRow
            nested
            title={t("notifications.errors")}
            detail={t("notifications.errorsDetail")}
            trail={
              <SwitchControl
                id="settings-notifications-errors"
                checked={prefs().errors}
                disabled={nestedDisabled()}
                ariaLabel={t("notifications.errors")}
                onChange={(checked) => void toggle("errors", checked)}
              />
            }
          />
          <SettingRow
            nested
            title={t("notifications.lifecycle")}
            detail={t("notifications.lifecycleDetail")}
            trail={
              <SwitchControl
                id="settings-notifications-lifecycle"
                checked={prefs().lifecycle}
                disabled={nestedDisabled()}
                ariaLabel={t("notifications.lifecycle")}
                onChange={(checked) => void toggle("lifecycle", checked)}
              />
            }
          />
        </SettingsGroup>
      </Show>

      <Show when={loadFailed()}>
        <Button disabled={loading()} onClick={() => void refresh()}>
          {t("common.retry")}
        </Button>
      </Show>

      <p
        id="settings-notifications-status"
        class={feedback() ? "result" : loading() && !loaded() ? "note" : "sr-only"}
        role="status"
        aria-live="polite"
      >
        {feedback() || (loading() && !loaded() ? t("view.loading") : "")}
      </p>
    </>
  );
}
