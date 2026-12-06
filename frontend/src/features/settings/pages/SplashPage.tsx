import {createEffect, createSignal, For, Show} from "solid-js";
import {SplashService} from "../../../../bindings/github.com/local/dsh-work/internal/splash";
import {useLocale} from "../../../core/reactive/solid";
import {Button, Icon, SettingsGroup} from "../../../design-system/primitives/index";
import {createSplashContainer, type SplashContainer, type SplashInfo} from "../../../splash/container";
import {builtinScenes} from "../../../splash/scene";

export function SplashPage() {
  const {t} = useLocale();
  const [items, setItems] = createSignal<SplashInfo[]>([]);
  const [openId, setOpenId] = createSignal<string | undefined>(undefined);
  const [busy, setBusy] = createSignal(false);
  const [statusMessage, setStatusMessage] = createSignal("");
  const [visible, setVisible] = createSignal(false);
  const [stageEl, setStageEl] = createSignal<HTMLDivElement | undefined>(undefined);

  let listRef: HTMLDivElement | undefined;
  let container: SplashContainer | undefined;
  let previewState: "waiting" | "ready" | "failed" = "waiting";
  let refreshRevision = 0;

  const itemName = (item: SplashInfo) => (item.builtin ? t(builtinScenes[item.id]?.nameKey ?? item.id) : item.name);
  const openItem = () => items().find((item) => item.id === openId());

  function releasePreview() {
    container?.dispose();
    container = undefined;
    previewState = "waiting";
  }

  function finishPreview(outcome: "ready" | "failed") {
    if (previewState !== "waiting") container?.reset();
    previewState = outcome;
    void container?.finish(outcome);
  }

  async function refresh() {
    const revision = ++refreshRevision;
    try {
      const next = ((await SplashService.List()) ?? []) as SplashInfo[];
      if (revision !== refreshRevision) return;
      setItems(next);
      if (!next.some((item) => item.id === openId())) {
        setOpenId(next.find((item) => item.selected)?.id ?? next[0]?.id);
      }
    } catch {
      if (revision === refreshRevision) setStatusMessage(t("splash.actionFailed"));
    }
  }

  async function runAction(work: () => Promise<unknown>, failureKey: string) {
    if (busy()) return;
    setBusy(true);
    setStatusMessage("");
    try {
      await work();
    } catch {
      setStatusMessage(t(failureKey));
    } finally {
      setBusy(false);
      await refresh();
    }
  }

  function browse(id: string) {
    if (busy()) return;
    setOpenId((prev) => (prev === id ? undefined : id));
  }

  function onListKeyDown(event: KeyboardEvent) {
    const target = event.target as HTMLElement | null;
    if (target?.closest("#splash-preview") || busy()) return;
    const list = items();
    if (list.length === 0) return;
    const index = list.findIndex((item) => item.id === openId());
    const move = (
      {ArrowDown: index + 1, ArrowUp: index - 1, Home: 0, End: list.length - 1} as Record<string, number>
    )[event.key];
    if (move === undefined) return;
    event.preventDefault();
    const next = list[(move + list.length) % list.length];
    if (next.id !== openId()) setOpenId(next.id);
    listRef?.querySelector<HTMLButtonElement>(`[data-splash-id="${CSS.escape(next.id)}"]`)?.focus();
  }

  // Mount and dispose the live splash preview container only while visible and an item is expanded.
  createEffect(
    () => [visible(), openItem(), stageEl()] as const,
    ([isVisible, current, stage]) => {
      releasePreview();
      if (!isVisible || !current || !stage) return;
      const nextContainer = createSplashContainer();
      container = nextContainer;
      previewState = "waiting";
      void nextContainer.mount(stage, current);
      return () => {
        if (container === nextContainer) {
          releasePreview();
        } else {
          nextContainer.dispose();
        }
      };
    },
  );

  // Observe whether #manager-section-splash and #manager-surface are currently visible.
  createEffect(
    () => undefined,
    () => {
      const section = document.getElementById("manager-section-splash");
      const surface = document.getElementById("manager-surface");
      const checkVisible = () => Boolean(section && !section.hidden && !surface?.hidden);
      let wasVisible = false;
      const sync = () => {
        const now = checkVisible();
        if (now === wasVisible) return;
        wasVisible = now;
        setVisible(now);
        if (now) {
          setOpenId(undefined);
          setStatusMessage("");
          void refresh();
        } else {
          releasePreview();
        }
      };
      const observer = new MutationObserver(sync);
      if (section) observer.observe(section, {attributes: true, attributeFilter: ["hidden"]});
      if (surface) observer.observe(surface, {attributes: true, attributeFilter: ["hidden"]});
      sync();
      const onPageHide = () => {
        observer.disconnect();
        refreshRevision += 1;
        releasePreview();
      };
      window.addEventListener("pagehide", onPageHide, {once: true});
      return () => {
        observer.disconnect();
        refreshRevision += 1;
        releasePreview();
        window.removeEventListener("pagehide", onPageHide);
      };
    },
  );

  return (
    <>
      <SettingsGroup>
        <div
          ref={listRef}
          id="splash-list"
          class="rows splash-list"
          aria-label={t("manager.splash")}
          onKeyDown={onListKeyDown}
        >
          <For each={items()}>
            {(item, index) => {
              const isOpen = () => item.id === openId();
              const isTabStop = () => isOpen() || (!openId() && index() === 0);
              const detail = () =>
                `${t(`splash.kind.${item.kind}`)}${item.selected ? ` · ${t("splash.inUse")}` : ""}`;
              return (
                <div class={isOpen() ? "splash-entry is-open" : "splash-entry"}>
                  <button
                    type="button"
                    class="row splash-list-item"
                    data-splash-id={item.id}
                    tabindex={isTabStop() ? 0 : -1}
                    aria-expanded={isOpen() ? "true" : "false"}
                    aria-controls={isOpen() ? "splash-preview" : undefined}
                    disabled={busy()}
                    onClick={() => browse(item.id)}
                  >
                    <span class="splash-list-copy">
                      <strong>{itemName(item)}</strong>
                      <span>{detail()}</span>
                    </span>
                    <Icon name="chevron-right" />
                  </button>

                  <Show when={isOpen()}>
                    <div id="splash-preview" class="splash-preview" role="region" aria-labelledby="splash-preview-name">
                      <strong id="splash-preview-name" class="sr-only">
                        {itemName(item)}
                      </strong>
                      <div
                        id="splash-preview-stage"
                        class="splash-preview-stage"
                        ref={(el) => setStageEl(el)}
                      />
                      <div class="actions">
                        <span id="splash-preview-states" class="actions" hidden={item.kind !== "scene"}>
                          <Button
                            id="splash-preview-waiting"
                            size="compact"
                            disabled={busy()}
                            onClick={() => {
                              previewState = "waiting";
                              container?.reset();
                            }}
                          >
                            {t("splash.preview.waiting")}
                          </Button>
                          <Button
                            id="splash-preview-ready"
                            size="compact"
                            disabled={busy()}
                            onClick={() => finishPreview("ready")}
                          >
                            {t("splash.preview.ready")}
                          </Button>
                          <Button
                            id="splash-preview-failed"
                            size="compact"
                            disabled={busy()}
                            onClick={() => finishPreview("failed")}
                          >
                            {t("splash.preview.failed")}
                          </Button>
                        </span>
                        <Show when={!item.selected}>
                          <Button
                            id="splash-use"
                            variant="primary"
                            disabled={busy()}
                            onClick={() => void runAction(() => SplashService.Select(item.id), "splash.actionFailed")}
                          >
                            {t("splash.use")}
                          </Button>
                        </Show>
                        <Show when={!item.builtin}>
                          <Button
                            id="splash-remove"
                            variant="danger"
                            disabled={busy()}
                            onClick={() => {
                              if (!window.confirm(t("confirm.removeSplash", {name: itemName(item)}))) return;
                              void runAction(async () => {
                                await SplashService.Remove(item.id);
                                setOpenId(undefined);
                                releasePreview();
                              }, "splash.actionFailed");
                            }}
                          >
                            {t("splash.remove")}
                          </Button>
                        </Show>
                      </div>
                    </div>
                  </Show>
                </div>
              );
            }}
          </For>
        </div>

        <div class="row splash-footer">
          <div class="actions">
            <Button
              id="splash-import"
              disabled={busy()}
              onClick={() =>
                void runAction(async () => {
                  const imported = await SplashService.Import();
                  if (imported) {
                    setOpenId(imported.id);
                    releasePreview();
                  }
                }, "splash.importFailed")
              }
            >
              {t("splash.import")}
            </Button>
          </div>
        </div>
      </SettingsGroup>

      <p id="splash-status" class="result" role="status" aria-live="polite">
        {statusMessage()}
      </p>
    </>
  );
}
