import {Show} from "solid-js";
import type {Capabilities} from "../../core/capabilities";
import {useCapabilities, useLocale} from "../../core/reactive/solid";
import {Icon} from "../../design-system/primitives/index";

export type CapabilityKey = keyof Capabilities;

const fallbackKeys: Record<CapabilityKey, string> = {
  runtimeInstall: "capabilities.runtimeInstallUnavailable",
  embeddedBrowser: "capabilities.embeddedBrowserUnavailable",
  externalBrowser: "capabilities.externalBrowserUnavailable",
  computerControl: "capabilities.computerControlUnavailable",
  notifications: "capabilities.notificationsUnavailable",
  pet: "capabilities.petUnavailable",
};

/**
 * Displays a plain user-facing notice whenever a host capability is reported
 * unavailable. Never exposes raw internal `reason` codes.
 */
export function CapabilityNotice(props: {capability: CapabilityKey; titleKey?: string}) {
  const {t} = useLocale();
  const capabilities = useCapabilities();

  const status = () => capabilities()?.[props.capability];
  const unavailable = () => status()?.available === false;
  const message = () => {
    const remediation = status()?.remediation?.trim();
    return remediation || t(fallbackKeys[props.capability]);
  };

  return (
    <Show when={unavailable()}>
      <section class="section notice" role="status" aria-live="polite" data-capability-notice={props.capability}>
        <div class="notice-head">
          <Icon name="triangle-alert" />
          <div>
            <strong>{t(props.titleKey ?? "capabilities.unavailableTitle")}</strong>
            <p class="note">{message()}</p>
          </div>
        </div>
      </section>
    </Show>
  );
}
