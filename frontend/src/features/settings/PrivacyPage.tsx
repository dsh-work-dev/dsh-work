import {For} from "solid-js";
import {useLocale} from "../../core/reactive/solid";
import {Button, SettingRow, SettingsGroup, SettingsSection, Tag} from "../../design-system/primitives/index";
import type {SettingsSectionId} from "./registry";

const pinnedGuards = [
  "product-analytics",
  "desktop-product-telemetry",
  "feedback-otel-export",
  "session-log-contribution",
  "plugin-inventory-reporting",
] as const;

export function PrivacyPage() {
  const {t} = useLocale();
  return (
    <SettingsSection title={t("privacy.title")} description={t("privacy.desc")}>
      <SettingsGroup>
        <For each={pinnedGuards}>
          {(guard) => (
            <SettingRow
              title={<span class="mono">{guard}</span>}
              trail={<Tag tone="strong">{t("privacy.enforced")}</Tag>}
            />
          )}
        </For>
      </SettingsGroup>
    </SettingsSection>
  );
}

export function PermissionsPage(props: {onNavigate: (section: SettingsSectionId) => void}) {
  const {t} = useLocale();
  return (
    <SettingsSection title={t("manager.permissions")}>
      <SettingsGroup>
        <SettingRow
          title={t("manager.browser")}
          detail={t("permissions.browserEmpty")}
          trail={
            <Button onClick={() => props.onNavigate("browser")}>
              {t("manager.browser")}
            </Button>
          }
        />
        <SettingRow
          title={t("manager.computer")}
          detail={t("permissions.computerEmpty")}
          trail={
            <Button onClick={() => props.onNavigate("computer")}>
              {t("manager.computer")}
            </Button>
          }
        />
      </SettingsGroup>
    </SettingsSection>
  );
}
