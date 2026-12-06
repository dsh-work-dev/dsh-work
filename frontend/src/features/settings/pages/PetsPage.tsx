import {Events} from "@wailsio/runtime";
import {createEffect, createSignal, For, Show} from "solid-js";
import {PetSettingsService} from "../../../../bindings/github.com/local/dsh-work/internal/desktopclient";
import {useCapabilities, useLocale} from "../../../core/reactive/solid";
import {Button, Icon, SettingRow, SettingsGroup, SettingsSection, SwitchControl} from "../../../design-system/primitives/index";
import {CapabilityNotice} from "../CapabilityNotice";

type PetPanel = Awaited<ReturnType<typeof PetSettingsService.GetPetPanel>>;
type PetPreview = Awaited<ReturnType<typeof PetSettingsService.PreviewPet>>;
type PetItem = NonNullable<PetPanel["snapshot"]["items"]>[number];

const MIN_PET_SIZE_PERCENT = 50;
const MAX_PET_SIZE_PERCENT = 300;
const DEFAULT_PET_SIZE_PERCENT = 100;
const MAX_THUMBNAIL_REQUESTS = 4;

async function getPreviewImage(ref: string): Promise<string> {
  const url = await PetSettingsService.GetPetPreview(ref);
  if (!url.startsWith("/__pet_media/")) return url;
  return new Promise((resolve, reject) => {
    const video = document.createElement("video");
    video.muted = true;
    video.preload = "auto";
    const cleanup = () => {
      clearTimeout(timer);
      video.onloadeddata = null;
      video.onerror = null;
      video.pause();
      video.removeAttribute("src");
      video.load();
    };
    const timer = setTimeout(() => {
      cleanup();
      reject(new Error("Preview timed out"));
    }, 8000);
    video.onerror = () => {
      cleanup();
      reject(new Error("Preview unavailable"));
    };
    video.onloadeddata = () => {
      if (!video.videoWidth || !video.videoHeight || video.videoWidth > 4096 || video.videoHeight > 4096) {
        cleanup();
        reject(new Error("Invalid preview"));
        return;
      }
      const canvas = document.createElement("canvas");
      const scale = Math.min(1, 384 / video.videoWidth);
      canvas.width = video.videoWidth * scale;
      canvas.height = video.videoHeight * scale;
      canvas.getContext("2d")!.drawImage(video, 0, 0, canvas.width, canvas.height);
      const data = canvas.toDataURL("image/png");
      cleanup();
      resolve(data);
    };
    video.src = url;
  });
}

export function sortPetItems(items: readonly PetItem[]): PetItem[] {
  return [...items].sort((left, right) => {
    const name = left.displayName.localeCompare(right.displayName, undefined, {sensitivity: "base"});
    return name !== 0 ? name : left.stableSourceKey.localeCompare(right.stableSourceKey);
  });
}

export function filterPetItems(items: readonly PetItem[], query: string): PetItem[] {
  const needle = query.trim().toLocaleLowerCase();
  if (!needle) return [...items];
  return items.filter((item) => `${item.displayName}\n${item.description ?? ""}`.toLocaleLowerCase().includes(needle));
}

function clampPetSizePercent(value: number | undefined): number {
  if (!Number.isFinite(value)) return DEFAULT_PET_SIZE_PERCENT;
  return Math.min(MAX_PET_SIZE_PERCENT, Math.max(MIN_PET_SIZE_PERCENT, Math.round(value as number)));
}

function issueKeyForCode(code: string): string {
  if (code.includes("catalog-limit")) return "pets.invalid.tooMany";
  if (code.includes("manifest")) return "pets.invalid.manifest";
  if (code.includes("spritesheet") || code.includes("image")) return "pets.invalid.spritesheetMissing";
  if (code.includes("path") || code.includes("resource") || code.includes("symlink")) return "pets.invalid.path";
  if (code.includes("large") || code.includes("pixels")) return "pets.invalid.tooLarge";
  if (code.includes("conflict")) return "pets.invalid.conflict";
  return "pets.invalid.manifest";
}

export interface PetsPageProps {
  onRegisterRefresh?: (refresh: () => Promise<boolean>) => void;
}

export function PetsPage(props: PetsPageProps) {
  const {t} = useLocale();
  const capabilities = useCapabilities();

  const [panel, setPanel] = createSignal<PetPanel | undefined>(undefined);
  const [browseKey, setBrowseKey] = createSignal<string | undefined>(undefined);
  const [searchQuery, setSearchQuery] = createSignal("");
  const [preview, setPreview] = createSignal<PetPreview | undefined>(undefined);
  const [previewDataURL, setPreviewDataURL] = createSignal("");
  const [previewFailure, setPreviewFailure] = createSignal("");
  const [thumbnails, setThumbnails] = createSignal<Record<string, string | null>>({});
  const [loading, setLoading] = createSignal(true);
  const [refreshing, setRefreshing] = createSignal(false);
  const [switching, setSwitching] = createSignal(false);
  const [visibilityBusy, setVisibilityBusy] = createSignal(false);
  const [alwaysOnTopBusy, setAlwaysOnTopBusy] = createSignal(false);
  const [visibilityFailure, setVisibilityFailure] = createSignal("");
  const [alwaysOnTopFailure, setAlwaysOnTopFailure] = createSignal("");
  const [sizeFailure, setSizeFailure] = createSignal("");
  const [sizePercent, setSizePercent] = createSignal(DEFAULT_PET_SIZE_PERCENT);

  let listRef: HTMLDivElement | undefined;
  let previewRequest = 0;
  let thumbnailEpoch = 0;
  const thumbnailRequests = new Map<string, number>();
  let sizeTimer: number | undefined;
  let sizeRequest = 0;
  let pendingSize: {request: number; percent: number} | undefined;
  let sizeCommitInFlight = false;

  const hostUnavailable = () => capabilities()?.pet.available === false;
  const selectedKey = () => panel()?.preference.selectedKey ?? undefined;

  const visibleItems = () => {
    const sorted = sortPetItems(panel()?.snapshot.items ?? []);
    return filterPetItems(sorted, searchQuery());
  };

  const visibleIssues = () => (panel()?.snapshot.issues ?? []).filter((issue) => issue.severity !== "info");

  const scanning = () => loading() || (refreshing() && panel()?.snapshot.scanState === "never-scanned");

  const keyboardKey = () => {
    const items = visibleItems();
    return (
      items.find((item) => item.stableSourceKey === browseKey() && item.availability === "ready")?.stableSourceKey ??
      items.find((item) => item.availability === "ready")?.stableSourceKey
    );
  };

  function cancelSizeCommit() {
    sizeRequest += 1;
    pendingSize = undefined;
    if (sizeTimer !== undefined) {
      window.clearTimeout(sizeTimer);
      sizeTimer = undefined;
    }
  }

  function applyPanel(next: PetPanel) {
    setPanel(next);
    setSizePercent(clampPetSizePercent(next.sizePercent));
    const committed = next.preference.selectedKey ?? undefined;
    const currentBrowse = browseKey();
    if (!currentBrowse || !(next.snapshot.items ?? []).some((item) => item.stableSourceKey === currentBrowse)) {
      setBrowseKey(committed);
    }
  }

  function loadThumbnail(key: string) {
    if (key in thumbnails() || thumbnailRequests.has(key) || thumbnailRequests.size >= MAX_THUMBNAIL_REQUESTS) {
      return;
    }
    if (document.visibilityState !== "visible" || !document.hasFocus()) {
      return;
    }
    const epoch = thumbnailEpoch;
    thumbnailRequests.set(key, epoch);
    void PetSettingsService.PreviewPet(key)
      .then(async (next) => {
        const dataURL = await getPreviewImage(next.previewRef);
        if (thumbnailRequests.get(key) === epoch) thumbnailRequests.delete(key);
        if (epoch !== thumbnailEpoch) return;
        setThumbnails((prev) => ({...prev, [key]: dataURL || null}));
      })
      .catch(() => {
        if (thumbnailRequests.get(key) === epoch) thumbnailRequests.delete(key);
        if (epoch !== thumbnailEpoch) return;
        setThumbnails((prev) => ({...prev, [key]: null}));
      });
  }

  async function browse(key: string) {
    setBrowseKey(key);
    setPreview(undefined);
    setPreviewDataURL("");
    setPreviewFailure("");
    const request = ++previewRequest;
    if (document.visibilityState !== "visible" || !document.hasFocus()) {
      return;
    }
    try {
      const next = await PetSettingsService.PreviewPet(key);
      if (request !== previewRequest || browseKey() !== key) return;
      setPreview(next);
      try {
        const dataURL = await getPreviewImage(next.previewRef);
        if (request !== previewRequest || browseKey() !== key) return;
        setPreviewDataURL(dataURL);
        setPreviewFailure(dataURL ? "" : t("pets.preview.unavailable"));
        if (dataURL) {
          setThumbnails((prev) => ({...prev, [key]: dataURL}));
        }
      } catch {
        if (request !== previewRequest || browseKey() !== key) return;
        setPreviewFailure(t("pets.preview.unavailable"));
      }
    } catch {
      if (request !== previewRequest || browseKey() !== key) return;
      setPreviewFailure(t("pets.preview.unavailable"));
    }
  }

  async function refreshCatalog() {
    if (refreshing()) return;
    cancelSizeCommit();
    setRefreshing(true);
    thumbnailEpoch += 1;
    thumbnailRequests.clear();
    setThumbnails({});
    setPreview(undefined);
    setPreviewDataURL("");
    setPreviewFailure("");
    try {
      applyPanel(await PetSettingsService.RefreshPetCatalog());
      const key = browseKey();
      if (key && document.visibilityState === "visible" && document.hasFocus()) {
        void browse(key);
      }
    } catch {
      setPreviewFailure(t("pets.refresh.failed"));
    } finally {
      setRefreshing(false);
    }
  }

  async function refresh(): Promise<boolean> {
    cancelSizeCommit();
    setLoading(true);
    try {
      const next = await PetSettingsService.GetPetPanel();
      applyPanel(next);
      if (next.snapshot.scanState === "never-scanned") {
        await refreshCatalog();
      } else {
        const key = browseKey();
        if (key) void browse(key);
      }
      return true;
    } catch {
      setPreviewFailure(t("error.loadSettings"));
      return false;
    } finally {
      setLoading(false);
    }
  }

  async function onVisibilityChange(nextValue: boolean) {
    if (visibilityBusy() || hostUnavailable()) return;
    setVisibilityFailure("");
    setVisibilityBusy(true);
    try {
      applyPanel(await PetSettingsService.SetPetVisibility(nextValue));
    } catch {
      setVisibilityFailure(t("error.saveSettings"));
    } finally {
      setVisibilityBusy(false);
    }
  }

  async function onAlwaysOnTopChange(nextValue: boolean) {
    if (alwaysOnTopBusy() || hostUnavailable()) return;
    setAlwaysOnTopFailure("");
    setAlwaysOnTopBusy(true);
    try {
      applyPanel(await PetSettingsService.SetPetAlwaysOnTop(nextValue));
    } catch {
      setAlwaysOnTopFailure(t("error.saveSettings"));
    } finally {
      setAlwaysOnTopBusy(false);
    }
  }

  const sizeDisabled = () =>
    !selectedKey() || switching() || refreshing() || loading() || panel()?.sizeAvailable === false || hostUnavailable();

  function hasCurrentPendingSize(): boolean {
    return pendingSize !== undefined && pendingSize.request === sizeRequest;
  }

  async function commitSize() {
    if (sizeCommitInFlight || !pendingSize) return;
    const {request, percent} = pendingSize;
    pendingSize = undefined;
    if (request !== sizeRequest || sizeDisabled()) return;
    sizeCommitInFlight = true;
    try {
      const next = await PetSettingsService.SetPetSize(percent);
      if (request !== sizeRequest) return;
      applyPanel(next);
    } catch {
      if (request !== sizeRequest) return;
      setSizeFailure(t("pets.size.failed"));
    } finally {
      sizeCommitInFlight = false;
      if (hasCurrentPendingSize()) {
        void commitSize();
      }
    }
  }

  function scheduleSizeCommit(rawValue: string, immediate = false) {
    setSizeFailure("");
    const parsed = Number(rawValue);
    const percent = Number.isFinite(parsed) ? clampPetSizePercent(parsed) : undefined;
    cancelSizeCommit();
    if (percent !== undefined) setSizePercent(percent);
    if (percent === undefined || sizeDisabled()) {
      setSizePercent(clampPetSizePercent(panel()?.sizePercent));
      return;
    }
    const request = sizeRequest;
    pendingSize = {request, percent};
    if (immediate) {
      void commitSize();
      return;
    }
    sizeTimer = window.setTimeout(() => {
      sizeTimer = undefined;
      void commitSize();
    }, 160);
  }

  async function selectPet() {
    setPreviewFailure("");
    const key = browseKey();
    if (!key) {
      setPreviewFailure(t("pets.selectFirst"));
      return;
    }
    cancelSizeCommit();
    setSwitching(true);
    try {
      applyPanel(await PetSettingsService.SelectPet(key));
    } catch {
      setPreviewFailure(t("pets.switchFailed"));
    } finally {
      setSwitching(false);
    }
  }

  async function clearSelection() {
    setPreviewFailure("");
    cancelSizeCommit();
    setSwitching(true);
    try {
      applyPanel(await PetSettingsService.ClearPetSelection());
      setBrowseKey(undefined);
      setPreview(undefined);
      setPreviewDataURL("");
      setPreviewFailure("");
    } catch {
      setPreviewFailure(t("error.saveSettings"));
    } finally {
      setSwitching(false);
    }
  }

  function moveBrowse(delta: number, boundary?: "start" | "end") {
    const ready = visibleItems().filter((item) => item.availability === "ready");
    if (ready.length === 0) return;
    const currentIndex = ready.findIndex((item) => item.stableSourceKey === browseKey());
    const index =
      boundary === "start"
        ? 0
        : boundary === "end"
          ? ready.length - 1
          : (currentIndex < 0 ? (delta > 0 ? -1 : 0) : currentIndex) + delta;
    const next = ready[(index + ready.length) % ready.length];
    if (next) {
      void browse(next.stableSourceKey);
      listRef?.querySelector<HTMLButtonElement>(`[data-pet-key="${CSS.escape(next.stableSourceKey)}"]`)?.focus();
    }
  }

  function onListKeyDown(event: KeyboardEvent) {
    const target = event.target as HTMLElement | null;
    if (target?.closest("#pets-preview")) return;
    switch (event.key) {
      case "ArrowDown":
        event.preventDefault();
        moveBrowse(1);
        break;
      case "ArrowUp":
        event.preventDefault();
        moveBrowse(-1);
        break;
      case "Home":
        event.preventDefault();
        moveBrowse(0, "start");
        break;
      case "End":
        event.preventDefault();
        moveBrowse(0, "end");
        break;
      case "Enter":
      case " ": {
        const active = document.activeElement;
        if (active instanceof HTMLButtonElement && active.dataset.petKey) {
          event.preventDefault();
          void browse(active.dataset.petKey);
        }
        break;
      }
    }
  }

  // Trigger lazy thumbnail loading whenever visible ready items change.
  createEffect(
    () => visibleItems(),
    (items) => {
      if (scanning() || !panel()) return;
      for (const item of items) {
        if (item.availability === "ready") loadThumbnail(item.stableSourceKey);
      }
    },
  );

  // Mount lifecycle: register refresh, live pet-panel events, and visibility/focus pause-resume.
  createEffect(
    () => undefined,
    () => {
      props.onRegisterRefresh?.(refresh);
      const offPetPanel = Events.On("pet-panel", (event) => {
        if (event?.data && typeof event.data === "object") {
          applyPanel(event.data as PetPanel);
        }
      });
      const pausePreview = () => {
        previewRequest += 1;
        thumbnailEpoch += 1;
        setPreviewDataURL("");
      };
      const onVisibilityChangeDoc = () => {
        if (document.visibilityState !== "visible") pausePreview();
      };
      const onFocus = () => {
        const key = browseKey();
        if (key) void browse(key);
      };
      window.addEventListener("blur", pausePreview);
      document.addEventListener("visibilitychange", onVisibilityChangeDoc);
      window.addEventListener("focus", onFocus);
      return () => {
        offPetPanel();
        cancelSizeCommit();
        window.removeEventListener("blur", pausePreview);
        document.removeEventListener("visibilitychange", onVisibilityChangeDoc);
        window.removeEventListener("focus", onFocus);
      };
    },
  );

  const visibilityStatusText = () => {
    if (visibilityFailure()) return visibilityFailure();
    const current = panel();
    if (!current) return "";
    if (!current.preference.selectedKey) return t("pets.noSelection.status");
    if (current.runtime.effectiveVisibility === "paused") return t("pets.visibility.paused");
    return "";
  };

  const sizeStatusText = () => {
    if (sizeFailure()) return sizeFailure();
    if (!selectedKey()) return "";
    if (panel()?.sizeAvailable === false) return t("pets.size.unavailable");
    return "";
  };

  const previewMessageText = () => {
    const current = panel();
    if (current?.runtime.selectionStatus === "unavailable" && browseKey() === selectedKey()) {
      return t("pets.selectedUnavailable");
    }
    if (current?.snapshot.stale) return t("pets.refresh.staleError");
    return previewFailure();
  };

  const listCountText = () =>
    scanning() || !panel() ? "—" : t("pets.list.count", {count: panel()?.snapshot.items?.length ?? 0});

  const emptyTitleText = () => {
    if (scanning()) return t("pets.loading");
    if (!panel() && !loading()) return t("view.unavailable");
    return searchQuery().trim() ? t("pets.noSearchResults") : t("pets.empty.title");
  };

  const showEmptyDescription = () => !scanning() && !!panel() && !searchQuery().trim();

  return (
    <>
      <CapabilityNotice capability="pet" />

      <SettingsSection title={t("pets.displaySection")}>
        <SettingsGroup class="pets-display">
          <Show when={panel()}>
            <SettingRow
              title={t("pets.visibility.label")}
              trail={
                <SwitchControl
                  id="pets-visibility"
                  checked={panel()?.preference.visibilityIntent === "visible"}
                  disabled={!panel()?.preference.selectedKey || switching() || refreshing() || visibilityBusy() || hostUnavailable()}
                  ariaLabel={t("pets.visibility.label")}
                  onChange={(checked) => void onVisibilityChange(checked)}
                />
              }
            />
          </Show>
          <SettingRow
            title={t("pets.alwaysOnTop.label")}
            trail={
              <SwitchControl
                id="pets-always-on-top"
                checked={panel()?.preference.alwaysOnTop ?? false}
                disabled={!panel()?.preference || switching() || refreshing() || alwaysOnTopBusy() || hostUnavailable()}
                ariaLabel={t("pets.alwaysOnTop.label")}
                onChange={(checked) => void onAlwaysOnTopChange(checked)}
              />
            }
          />
          <div class="row pets-size-row">
            <div class="row-main">
              <strong id="pets-size-label">{t("pets.size.label")}</strong>
            </div>
            <div class="row-trail pets-size-control">
              <output id="pets-size-value" for="pets-size">
                {`${sizePercent()}%`}
              </output>
              <div class="pets-size-slider">
                <input
                  id="pets-size"
                  type="range"
                  min={MIN_PET_SIZE_PERCENT}
                  max={MAX_PET_SIZE_PERCENT}
                  step="5"
                  value={sizePercent()}
                  list="pets-size-ticks"
                  aria-labelledby="pets-size-label"
                  aria-describedby="pets-size-status"
                  disabled={sizeDisabled()}
                  onInput={(e) => scheduleSizeCommit(e.currentTarget.value)}
                  onChange={(e) => scheduleSizeCommit(e.currentTarget.value, true)}
                />
                <datalist id="pets-size-ticks">
                  <option value="50" label="50%" />
                  <option value="100" label="100%" />
                  <option value="150" label="150%" />
                  <option value="200" label="200%" />
                  <option value="250" label="250%" />
                  <option value="300" label="300%" />
                </datalist>
                <div class="pets-size-ticks" aria-hidden="true">
                  <span>50%</span>
                  <span>125%</span>
                  <span>200%</span>
                  <span>300%</span>
                </div>
              </div>
            </div>
          </div>
        </SettingsGroup>
        <p id="pets-visibility-status" class="result" role="status" aria-live="polite">
          {visibilityStatusText()}
        </p>
        <p id="pets-always-on-top-status" class="result" role="status" aria-live="polite">
          {alwaysOnTopFailure()}
        </p>
        <p id="pets-size-status" class="result" role="status" aria-live="polite">
          {sizeStatusText()}
        </p>
      </SettingsSection>

      <SettingsSection
        title={t("pets.list.title")}
        trailing={
          <>
            <span id="pets-list-count" class="note">
              {listCountText()}
            </span>
            <Button
              id="pets-refresh"
              disabled={refreshing() || switching()}
              onClick={() => void (panel() ? refreshCatalog() : refresh())}
            >
              {refreshing() ? t("pets.refresh.inProgress") : t("pets.refresh.action")}
            </Button>
          </>
        }
      >
        <SettingsGroup>
          <div class="row pets-search-row">
            <label class="row-main pets-search-label" for="pets-search">
              <span class="sr-only">{t("pets.search.placeholder")}</span>
              <input
                id="pets-search"
                type="search"
                placeholder={t("pets.search.placeholder")}
                autocomplete="off"
                value={searchQuery()}
                disabled={!panel() || switching() || refreshing()}
                onInput={(e) => setSearchQuery(e.currentTarget.value)}
              />
            </label>
          </div>
          <div
            ref={listRef}
            id="pets-list"
            class="rows pets-list"
            aria-label={t("pets.list.title")}
            tabindex={keyboardKey() ? -1 : 0}
            onKeyDown={onListKeyDown}
          >
            <Show when={!scanning() && panel()}>
              <For each={visibleItems()}>
                {(item) => {
                  const isOpen = () => item.stableSourceKey === browseKey();
                  const thumbUrl = () => thumbnails()[item.stableSourceKey];
                  const sourceLabel = () =>
                    item.sourceBadge === "dsh-native" ? t("pets.source.dsh") : t("pets.source.codex");
                  const detailText = () =>
                    `${sourceLabel()}${item.current ? ` · ${t("pets.current.status")}` : ""}`;
                  return (
                    <div class={isOpen() ? "pets-entry is-open" : "pets-entry"}>
                      <button
                        type="button"
                        class="row pets-list-item"
                        data-pet-key={item.stableSourceKey}
                        tabindex={item.stableSourceKey === keyboardKey() ? 0 : -1}
                        aria-expanded={isOpen() ? "true" : "false"}
                        aria-controls={isOpen() ? "pets-preview" : undefined}
                        disabled={switching() || refreshing() || item.availability !== "ready"}
                        onClick={() => {
                          if (browseKey() !== item.stableSourceKey) void browse(item.stableSourceKey);
                        }}
                      >
                        <span
                          class={thumbUrl() ? "pets-thumbnail" : "pets-thumbnail is-placeholder"}
                          aria-hidden="true"
                        >
                          <Show when={thumbUrl()}>
                            {(src) => <img src={src()} alt="" decoding="async" />}
                          </Show>
                        </span>
                        <span class="pets-list-copy">
                          <strong>{item.displayName}</strong>
                          <span>{detailText()}</span>
                        </span>
                        <Icon name="chevron-right" />
                      </button>

                      <Show when={isOpen()}>
                        <div id="pets-preview" class="pets-preview" role="region" aria-labelledby="pets-preview-name">
                          <strong id="pets-preview-name" class="sr-only">
                            {item.displayName || preview()?.displayName || ""}
                          </strong>
                          <div id="pets-preview-stage" class="pets-preview-stage" aria-live="polite">
                            <Show
                              when={previewDataURL()}
                              fallback={
                                <div id="pets-preview-placeholder" class="pets-preview-placeholder" role="status">
                                  {t(previewFailure() ? "pets.preview.unavailable" : "pets.preview.loading")}
                                </div>
                              }
                            >
                              {(src) => (
                                <img id="pets-preview-image" src={src()} alt={preview()?.displayName ?? ""} />
                              )}
                            </Show>
                          </div>
                          <div class="pets-preview-foot">
                            <div class="pets-preview-copy">
                              <p id="pets-preview-message" role="status" aria-live="polite">
                                {previewMessageText()}
                              </p>
                              <p id="pets-preview-description" class="pets-description">
                                {item.description ?? preview()?.description ?? ""}
                              </p>
                            </div>
                            <div class="actions">
                              <Button
                                id="pets-clear"
                                variant="quiet"
                                disabled={!selectedKey() || switching()}
                                onClick={() => void clearSelection()}
                              >
                                {t("pets.clear.action")}
                              </Button>
                              <Show when={previewFailure() && !switching()}>
                                <Button
                                  id="pets-retry"
                                  disabled={switching()}
                                  onClick={() => {
                                    const key = browseKey();
                                    if (key) void browse(key);
                                  }}
                                >
                                  {t("pets.retry")}
                                </Button>
                              </Show>
                              <Button
                                id="pets-use"
                                variant="primary"
                                disabled={!browseKey() || switching() || browseKey() === selectedKey()}
                                onClick={() => void selectPet()}
                              >
                                {t("pets.use.action")}
                              </Button>
                            </div>
                          </div>
                        </div>
                      </Show>
                    </div>
                  );
                }}
              </For>
            </Show>
          </div>

          <Show when={scanning() || !panel() || visibleItems().length === 0}>
            <div id="pets-empty" class="row pets-empty">
              <div class="row-main">
                <strong id="pets-empty-title">{emptyTitleText()}</strong>
                <Show when={showEmptyDescription()}>
                  <span id="pets-empty-description">{t("pets.empty.description")}</span>
                </Show>
              </div>
            </div>
          </Show>
        </SettingsGroup>

        <Show when={!scanning() && panel() && visibleIssues().length > 0}>
          <details id="pets-invalid-issues" class="pets-invalid-issues">
            <summary>
              <span id="pets-invalid-summary">{t("pets.invalid.summary", {count: visibleIssues().length})}</span>
            </summary>
            <div id="pets-invalid-issue-list">
              <For each={visibleIssues()}>
                {(issue) => <p class="note">{t(issueKeyForCode(issue.code))}</p>}
              </For>
            </div>
          </details>
        </Show>
      </SettingsSection>
    </>
  );
}
