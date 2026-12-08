import {createEffect, createMemo, createSignal, For, Show} from "solid-js";
import {useLocale} from "../../core/reactive/solid";
import {Icon} from "../../design-system/primitives/index";
import {itemsInGroup, settingsNavGroups, settingsNavItems, type SettingsSectionId} from "./registry";

export interface SettingsSidebarProps {
  activeSection: () => SettingsSectionId;
  hasUpdateBadge: () => boolean;
  onSelect: (section: SettingsSectionId) => void;
  onClose: () => void;
}

export function SettingsSidebar(props: SettingsSidebarProps) {
  const {t} = useLocale();
  const [query, setQuery] = createSignal("");
  const isMac = /Mac|iPhone|iPad|iPod/i.test(navigator.platform || navigator.userAgent);
  const shortcut = isMac ? "⌘K" : "Ctrl+K";
  let searchRef: HTMLInputElement | undefined;

  createEffect(
    () => undefined,
    () => {
      const onKeyDown = (e: KeyboardEvent) => {
        if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
          const surface = document.getElementById("manager-surface");
          if (surface && !surface.hidden) {
            e.preventDefault();
            searchRef?.focus();
            searchRef?.select();
          }
        }
      };
      window.addEventListener("keydown", onKeyDown);
      return () => window.removeEventListener("keydown", onKeyDown);
    },
  );

  const matches = createMemo(() => {
    const q = query().trim().toLowerCase();
    if (!q) return [];
    return settingsNavItems.filter((item) => {
      const label = t(item.labelKey).toLowerCase();
      return label.includes(q) || item.id.includes(q) || item.keywords.some((kw) => kw.toLowerCase().includes(q));
    });
  });

  const pick = (id: SettingsSectionId) => {
    setQuery("");
    props.onSelect(id);
  };

  return (
    <>
      <div class="shell-nav-header">
        <button id="manager-close" class="nav-item manager-back" type="button" onClick={props.onClose}>
          <Icon name="chevron-left" />
          <span>{t("manager.close")}</span>
        </button>

        <div class="settings-search">
          <span class="settings-search-icon" aria-hidden="true">
            <Icon name="search" />
          </span>
          <input
            ref={searchRef}
            type="search"
            value={query()}
            placeholder={t("settings.searchPlaceholder", {shortcut})}
            aria-label={t("settings.searchLabel")}
            aria-keyshortcuts={isMac ? "Meta+K" : "Control+K"}
            onInput={(e) => setQuery(e.currentTarget.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && matches().length > 0) {
                e.preventDefault();
                pick(matches()[0].id);
              } else if (e.key === "Escape" && query()) {
                e.stopPropagation();
                setQuery("");
              }
            }}
          />
        </div>

        <Show when={query().trim().length > 0}>
          <div class="settings-search-results" role="listbox">
            <Show
              when={matches().length > 0}
              fallback={<span class="note">{t("settings.searchEmpty")}</span>}
            >
              <For each={matches()}>
                {(item) => {
                  const group = settingsNavGroups.find((g) => g.id === item.group);
                  return (
                    <button
                      type="button"
                      class="settings-search-hit"
                      onClick={() => pick(item.id)}
                    >
                      <span>{t(item.labelKey)}</span>
                      <small>{group ? t(group.labelKey) : ""}</small>
                    </button>
                  );
                }}
              </For>
            </Show>
          </div>
        </Show>

        <select
          id="manager-section-select"
          class="nav-picker"
          aria-label={t("manager.settingsSections")}
          value={props.activeSection()}
          onChange={(e) => props.onSelect(e.currentTarget.value as SettingsSectionId)}
        >
          <For each={settingsNavGroups}>
            {(group) => (
              <optgroup label={t(group.labelKey)}>
                <For each={itemsInGroup(group.id)}>
                  {(item) => <option value={item.id}>{t(item.labelKey)}</option>}
                </For>
              </optgroup>
            )}
          </For>
        </select>
      </div>

      <nav class="shell-nav-scroll" aria-label={t("manager.settingsSections")}>
        <For each={settingsNavGroups}>
          {(group) => (
            <div class="nav-group" role="group" aria-labelledby={`settings-group-${group.id}`}>
              <h2 id={`settings-group-${group.id}`} class="nav-heading">
                {t(group.labelKey)}
              </h2>
              <For each={itemsInGroup(group.id)}>
                {(item) => (
                  <button
                    class="nav-item"
                    data-manager-section={item.id}
                    type="button"
                    aria-current={props.activeSection() === item.id ? "page" : undefined}
                    onClick={() => props.onSelect(item.id)}
                  >
                    <Icon name={item.icon} />
                    <span>{t(item.labelKey)}</span>
                    <Show when={item.badgeId === "about-update-badge"}>
                      <span
                        id="about-update-badge"
                        class="nav-badge"
                        hidden={!props.hasUpdateBadge()}
                      >
                        {t("about.updateBadge")}
                      </span>
                    </Show>
                  </button>
                )}
              </For>
            </div>
          )}
        </For>
      </nav>
    </>
  );
}
