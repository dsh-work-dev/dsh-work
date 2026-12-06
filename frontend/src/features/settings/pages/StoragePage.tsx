import {createEffect, createSignal, Show} from "solid-js";
import {StorageService} from "../../../../bindings/github.com/local/dsh-work/internal/desktopclient";
import type {State} from "../../../../bindings/github.com/local/dsh-work/internal/storagepaths/models";
import {useLocale} from "../../../core/reactive/solid";
import {Button, SettingRow, SettingsGroup, SwitchControl} from "../../../design-system/primitives/index";

function formatStorageError(error: unknown, fallback: string): string {
  return error instanceof Error && error.message ? error.message : fallback;
}

export function StoragePage() {
  const {t} = useLocale();

  const [state, setState] = createSignal<State | undefined>(undefined);
  const [root, setRoot] = createSignal("");
  const [user, setUser] = createSignal("");
  const [useDefault, setUseDefault] = createSignal(true);
  const [currentUserPath, setCurrentUserPath] = createSignal("");
  const [targetUserPath, setTargetUserPath] = createSignal("");
  const [dirty, setDirty] = createSignal(false);
  const [busy, setBusy] = createSignal(false);
  const [pickingRoot, setPickingRoot] = createSignal(false);
  const [pickingUser, setPickingUser] = createSignal(false);
  const [loadFailed, setLoadFailed] = createSignal(false);
  const [loading, setLoading] = createSignal(false);
  const [errorText, setErrorText] = createSignal("");

  let revision = 0;

  const report = (error: unknown) => {
    setErrorText(formatStorageError(error, t("view.unavailable")));
  };

  async function syncDerived(nextState: State | undefined, nextRoot: string, nextUser: string, nextUseDefault: boolean) {
    const token = ++revision;
    if (!nextState) return;
    const current = nextState.current;
    const saved = nextState.pending ?? current;
    const effectiveUser = nextUseDefault ? "" : nextUser;
    try {
      const [resolvedCurrentUser, resolvedSavedUser, resolvedTargetUser] = await Promise.all([
        current.userData || StorageService.DefaultUserDataPath(current.root),
        saved.userData || StorageService.DefaultUserDataPath(saved.root),
        effectiveUser || StorageService.DefaultUserDataPath(nextRoot),
      ]);
      if (token !== revision) return;
      setCurrentUserPath(resolvedCurrentUser);
      setTargetUserPath(resolvedTargetUser);
      setDirty(nextRoot !== saved.root || resolvedTargetUser !== resolvedSavedUser);
      setErrorText("");
    } catch (error) {
      if (token === revision) report(error);
    }
  }

  async function applyState(next: State) {
    setState(next);
    const choice = next.pending ?? next.current;
    const nextRoot = choice.root;
    const nextUser = choice.userData;
    setRoot(nextRoot);
    setUser(nextUser);
    let nextDefault = !nextUser;
    try {
      const defaultUser = await StorageService.DefaultUserDataPath(nextRoot);
      if (state() !== next) return;
      nextDefault = !nextUser || nextUser === defaultUser;
    } catch (error) {
      if (state() !== next) return;
      report(error);
    }
    setUseDefault(nextDefault);
    await syncDerived(next, nextRoot, nextUser, nextDefault);
  }

  async function refresh() {
    setLoading(true);
    try {
      const next = await StorageService.GetLocations();
      await applyState(next);
      setLoadFailed(false);
    } catch {
      setLoadFailed(true);
      setErrorText(t("view.unavailable"));
    } finally {
      setLoading(false);
    }
  }

  async function runUpdate(work: () => Promise<State>) {
    if (busy()) return;
    setBusy(true);
    setErrorText("");
    try {
      await applyState(await work());
    } catch (error) {
      report(error);
    } finally {
      setBusy(false);
    }
  }

  async function chooseFolder(kind: "root" | "user") {
    const currentState = state();
    if (!currentState || busy()) return;
    if (kind === "root" && pickingRoot()) return;
    if (kind === "user" && (pickingUser() || useDefault())) return;

    const currentPath = kind === "root" ? currentState.current.root : currentUserPath();
    if (kind === "root") setPickingRoot(true);
    else setPickingUser(true);
    try {
      const selected = await StorageService.ChooseDirectory(currentPath);
      if (!selected) return;
      if (kind === "root") {
        setRoot(selected);
        await syncDerived(currentState, selected, user(), useDefault());
      } else {
        setUser(selected);
        await syncDerived(currentState, root(), selected, useDefault());
      }
    } catch (error) {
      report(error);
    } finally {
      if (kind === "root") setPickingRoot(false);
      else setPickingUser(false);
    }
  }

  function onToggleDefault(checked: boolean) {
    setUseDefault(checked);
    void syncDerived(state(), root(), user(), checked);
  }

  function onCancel() {
    const currentState = state();
    if (dirty() && currentState) {
      void applyState(currentState);
    } else {
      void runUpdate(() => StorageService.CancelMigration());
    }
  }

  function onSave() {
    void runUpdate(() =>
      StorageService.SaveLocations({
        root: root(),
        userData: useDefault() ? "" : user(),
      }),
    );
  }

  createEffect(
    () => undefined,
    () => {
      void refresh();
    },
  );

  const currentRoot = () => state()?.current.root ?? "";
  const rootTargetVisible = () => Boolean(state() && root() && root() !== currentRoot());
  const userTargetVisible = () =>
    Boolean(state() && currentUserPath() && targetUserPath() && currentUserPath() !== targetUserPath());

  const statusText = () => {
    if (errorText()) return errorText();
    const currentState = state();
    if (!currentState) return "";
    if (currentState.error) return `${t("storage.failed")} ${currentState.error}`;
    if (currentState.pending && !dirty()) return t("storage.pending");
    return "";
  };

  const showCancel = () => dirty() || Boolean(state()?.pending);
  const saveDisabled = () => busy() || !dirty() || !root() || (!useDefault() && !user());

  return (
    <>
      <section class="section storage-location" aria-labelledby="storage-root-label">
        <div class="section-head">
          <h2 id="storage-root-label">{t("storage.root")}</h2>
        </div>
        <SettingsGroup>
          <div id="storage-root" class="row folder-picker" aria-busy={pickingRoot() ? "true" : undefined}>
            <span
              class="folder-picker-path"
              tabindex={0}
              aria-labelledby="storage-root-label"
              title={currentRoot()}
            >
              {currentRoot()}
            </span>
            <div class="folder-picker-actions">
              <Button
                class="button-secondary"
                disabled={busy() || !state() || pickingRoot()}
                onClick={() => void chooseFolder("root")}
              >
                {t("storage.choose")}
              </Button>
              <Button
                class="button-secondary"
                disabled={!currentRoot()}
                onClick={() => void StorageService.OpenLocation(false).catch(report)}
              >
                {t("storage.open")}
              </Button>
            </div>
          </div>
        </SettingsGroup>
        <Show when={rootTargetVisible()}>
          <p id="storage-root-target" class="result">
            {t("storage.moveTo", {path: root()})}
          </p>
        </Show>
      </section>

      <section class="section storage-location" aria-labelledby="storage-user-label">
        <div class="section-head">
          <h2 id="storage-user-label">{t("storage.user")}</h2>
        </div>
        <SettingsGroup>
          <div id="storage-user" class="row folder-picker" aria-busy={pickingUser() ? "true" : undefined}>
            <span
              class="folder-picker-path"
              tabindex={0}
              aria-labelledby="storage-user-label"
              title={currentUserPath()}
            >
              {currentUserPath()}
            </span>
            <div class="folder-picker-actions">
              <Button
                class="button-secondary"
                disabled={busy() || !state() || useDefault() || pickingUser()}
                onClick={() => void chooseFolder("user")}
              >
                {t("storage.choose")}
              </Button>
              <Button
                class="button-secondary"
                disabled={!currentUserPath()}
                onClick={() => void StorageService.OpenLocation(true).catch(report)}
              >
                {t("storage.open")}
              </Button>
            </div>
          </div>

          <SettingRow
            class="storage-default"
            title={t("storage.default")}
            trail={
              <SwitchControl
                id="storage-default"
                checked={useDefault()}
                disabled={busy() || !state()}
                ariaLabel={t("storage.default")}
                onChange={onToggleDefault}
              />
            }
          />

          <div class="row row-foot storage-actions">
            <p id="storage-status" class="row-main" role="status" aria-live="polite">
              {statusText()}
            </p>
            <Show when={loadFailed()}>
              <Button class="button-secondary" disabled={loading()} onClick={() => void refresh()}>
                {t("common.retry")}
              </Button>
            </Show>
            <div class="row-trail">
              <Show when={showCancel()}>
                <Button id="storage-cancel" disabled={busy()} onClick={onCancel}>
                  {t(dirty() ? "common.cancel" : "storage.cancel")}
                </Button>
              </Show>
              <Show when={dirty()}>
                <Button id="storage-save" variant="primary" disabled={saveDisabled()} onClick={onSave}>
                  {t("storage.save")}
                </Button>
              </Show>
            </div>
          </div>
        </SettingsGroup>
        <Show when={userTargetVisible()}>
          <p id="storage-user-target" class="result">
            {t("storage.moveTo", {path: targetUserPath()})}
          </p>
        </Show>
      </section>
    </>
  );
}
