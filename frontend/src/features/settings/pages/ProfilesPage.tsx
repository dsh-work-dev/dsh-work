import {createEffect, createSignal, For, Show} from "solid-js";
import {ManagerService, StorageService} from "../../../../bindings/github.com/local/dsh-work/internal/desktopclient";
import type {
  AppProfileMigrationAnalysis,
  AppProfileMigrationSource,
  ProfileBackupResult,
  ProfileCloneResult,
  ProfileInfo,
  ProfileRef,
  Snapshot as ManagerSnapshot,
} from "../../../../bindings/github.com/local/dsh-work/internal/dshmanager";
import type {Status as HostLifecycleStatus} from "../../../../bindings/github.com/local/dsh-work/internal/lifecycle/models";
import {useLocale} from "../../../core/reactive/solid";
import {Button, Icon, SettingsGroup, SettingsSection, Tag} from "../../../design-system/primitives/index";
import {managerErrorMessage, profileLabel, sameProfileRef} from "./managerShared";

export interface ProfilesPageProps {
  snapshot: () => ManagerSnapshot | undefined;
  hostStatus: () => HostLifecycleStatus | undefined;
  mutationBlocked: () => boolean;
  managedProfile: () => ProfileRef | undefined;
  profileView: () => "list" | "detail";
  onSelectProfile: (ref: ProfileRef) => void;
  onShowList: () => void;
  onAdoptSnapshot: (next: ManagerSnapshot, restoredProfile?: ProfileRef) => void;
  onSwitchToProfile: (ref: ProfileRef) => void;
  onOpenPlugins: () => void;
}

type MigrationDataKind = "patch" | "sessions" | "workspaces" | "credentials";

function isMigrationDataKind(kind: string): kind is MigrationDataKind {
  return kind === "patch" || kind === "sessions" || kind === "workspaces" || kind === "credentials";
}

export function ProfilesPage(props: ProfilesPageProps) {
  const {t, locale} = useLocale();

  const [renaming, setRenaming] = createSignal(false);
  const [renameValue, setRenameValue] = createSignal("");
  const [actionBusy, setActionBusy] = createSignal(false);
  const [exportInFlight, setExportInFlight] = createSignal(false);
  const [profilesFeedback, setProfilesFeedback] = createSignal("");
  const [profileResult, setProfileResult] = createSignal("");

  // Backup history & recovery state
  const [backups, setBackups] = createSignal<ProfileBackupResult[]>([]);
  const [backupsLoading, setBackupsLoading] = createSignal(false);
  const [backupsError, setBackupsError] = createSignal(false);
  const [showAllBackups, setShowAllBackups] = createSignal(false);
  const [backupBusy, setBackupBusy] = createSignal(false);
  const [backupFeedback, setBackupFeedback] = createSignal("");
  const [backupImportFeedback, setBackupImportFeedback] = createSignal("");
  const [createdBackup, setCreatedBackup] = createSignal<ProfileBackupResult | undefined>(undefined);
  const [backupOpenError, setBackupOpenError] = createSignal("");

  // Migration dialog state
  const [migrateTitle, setMigrateTitle] = createSignal("");
  const [migrateSource, setMigrateSource] = createSignal<AppProfileMigrationSource | undefined>(undefined);
  const [migrateProfiles, setMigrateProfiles] = createSignal<string[]>([]);
  const [migrateAnalysis, setMigrateAnalysis] = createSignal<AppProfileMigrationAnalysis | undefined>(undefined);
  const [migrateAnalyzing, setMigrateAnalyzing] = createSignal(false);
  const [migrateSubmitting, setMigrateSubmitting] = createSignal(false);
  const [migrateFeedback, setMigrateFeedback] = createSignal("");
  const [selectedPlugins, setSelectedPlugins] = createSignal<Record<string, boolean>>({});
  const [selectedData, setSelectedData] = createSignal<Record<string, boolean>>({});

  let renameInputRef: HTMLInputElement | undefined;
  let renameStartRef: HTMLButtonElement | undefined;
  let selectedProfileHeadingRef: HTMLHeadingElement | undefined;
  let profileListRef: HTMLDivElement | undefined;
  let backupHistoryDialogRef: HTMLDialogElement | undefined;
  let backupRefreshRef: HTMLButtonElement | undefined;
  let migrateDialogRef: HTMLDialogElement | undefined;

  let backupRequestToken = 0;
  let migrationGeneration = 0;
  let lastProfileKey = "";

  const profiles = () => (props.snapshot()?.profiles ?? []).filter((item) => item.exists || item.kind === "app");

  const managedItem = (): ProfileInfo | undefined => {
    const ref = props.managedProfile();
    if (!ref) return undefined;
    return profiles().find((item) => sameProfileRef(item.ref, ref));
  };

  const currentIsAppProfile = () => {
    const current = props.snapshot()?.current;
    return current?.profile.dataDirectoryId === "dsh-work" && current.profile.name === "dsh-work";
  };

  const isCurrentProfile = (item: ProfileInfo) => {
    const current = props.snapshot()?.current;
    return Boolean(current && sameProfileRef(item.ref, current.profile));
  };

  async function refreshBackups(ownerOverride?: ProfileRef) {
    const owner = ownerOverride ?? props.managedProfile();
    const token = ++backupRequestToken;
    setBackupsLoading(true);
    setBackupsError(false);
    setBackupFeedback("");
    if (!owner?.dataDirectoryId) {
      setBackups([]);
      setBackupsLoading(false);
      return;
    }
    try {
      const list = (await ManagerService.ListProfileBackups(owner)) ?? [];
      if (token !== backupRequestToken) return;
      const cur = props.managedProfile();
      if (!cur || cur.name !== owner.name || cur.dataDirectoryId !== owner.dataDirectoryId) return;
      setBackups(list);
    } catch {
      if (token === backupRequestToken) {
        setBackups([]);
        setBackupsError(true);
        setBackupFeedback(t("backup.listError"));
      }
    } finally {
      if (token === backupRequestToken) setBackupsLoading(false);
    }
  }

  // Reload backups & reset per-profile UI state when selected profile changes
  createEffect(
    () => {
      const ref = props.managedProfile();
      return ref ? `${ref.dataDirectoryId}/${ref.name}` : "";
    },
    (key) => {
      if (key === lastProfileKey) return;
      lastProfileKey = key;
      setRenaming(false);
      setProfileResult("");
      setProfilesFeedback("");
      setBackupFeedback("");
      setBackupOpenError("");
      setShowAllBackups(false);
      if (backupHistoryDialogRef?.open) backupHistoryDialogRef.close();
      const ref = props.managedProfile();
      if (ref) {
        setRenameValue(ref.name);
        void refreshBackups(ref);
      } else {
        setBackups([]);
      }
    },
  );

  // Keep renameValue synced when not actively renaming
  createEffect(
    () => managedItem()?.ref.name ?? "",
    (name) => {
      if (!renaming()) setRenameValue(name);
    },
  );

  // Focus heading on detail open or back button target on list return
  createEffect(
    () => props.profileView(),
    (view) => {
      if (view === "detail") {
        queueMicrotask(() => {
          selectedProfileHeadingRef?.focus({preventScroll: true});
        });
      }
    },
  );

  const backupSummaryText = () => {
    if (backupsLoading()) return t("view.loading");
    if (backupsError()) return t("backup.listError");
    const list = backups();
    if (list.length === 0) return t("backup.empty");
    const latest = [...list].sort((a, b) => b.createdAt.localeCompare(a.createdAt))[0];
    const formatted = new Intl.DateTimeFormat(locale(), {dateStyle: "medium", timeStyle: "short"}).format(
      new Date(latest.createdAt),
    );
    return t("backup.summary", {count: list.length, time: formatted});
  };

  function handleRestored(result: ProfileCloneResult) {
    setRenaming(false);
    props.onAdoptSnapshot(result.snapshot, result.profile);
    setProfileResult(t("backup.restored", {profile: result.profile.name}));
  }

  async function runBackupAction(
    work: () => Promise<void>,
    errorKey = "backup.restoreError",
    importing = false,
  ) {
    if (backupBusy() || props.mutationBlocked()) return;
    setBackupBusy(true);
    if (importing) setBackupImportFeedback("");
    else setBackupFeedback("");
    try {
      await work();
    } catch (error) {
      if (importing) setBackupImportFeedback(t(errorKey));
      else setBackupFeedback(t(errorKey));
      console.error(error);
    } finally {
      setBackupBusy(false);
      try {
        props.onAdoptSnapshot(await ManagerService.GetSnapshot());
      } catch {
        // Retain last snapshot.
      }
    }
  }

  async function onImportProfileBackup() {
    await runBackupAction(
      async () => {
        const result = await ManagerService.ImportProfileBackup();
        if (result) handleRestored(result);
      },
      "backup.restoreError",
      true,
    );
  }

  async function onCreateBackup() {
    const item = managedItem();
    if (!item?.exists || props.mutationBlocked() || actionBusy()) return;
    setActionBusy(true);
    setProfilesFeedback("");
    try {
      const result = await ManagerService.BackupProfile({profile: item.ref});
      setCreatedBackup(result);
      setBackupOpenError("");
      void refreshBackups(item.ref);
    } catch (error) {
      setProfilesFeedback(managerErrorMessage(error, "error.backupProfile"));
      console.error("Could not back up DSH profile", error);
    } finally {
      setActionBusy(false);
    }
  }

  async function onOpenCreatedBackupFolder() {
    const created = createdBackup();
    if (!created || backupBusy()) return;
    setBackupBusy(true);
    setBackupOpenError("");
    try {
      await ManagerService.OpenProfileBackups(created.profile);
    } catch {
      setBackupOpenError(t("backup.openError"));
    } finally {
      setBackupBusy(false);
    }
  }

  async function onRenameSubmit() {
    const item = managedItem();
    if (!item || !item.renamable || props.mutationBlocked() || actionBusy()) return;
    const nextName = renameValue().trim();
    if (!nextName) {
      setProfilesFeedback(t("error.profileNameRequired"));
      renameInputRef?.focus();
      return;
    }
    setActionBusy(true);
    setProfilesFeedback("");
    try {
      const next = await ManagerService.RenameProfile({profile: item.ref, newName: nextName});
      const renamedRef = {dataDirectoryId: item.ref.dataDirectoryId, name: nextName};
      setRenaming(false);
      props.onAdoptSnapshot(next, renamedRef);
      setProfilesFeedback(t("feedback.profileRenamed", {profile: nextName}));
      queueMicrotask(() => renameStartRef?.focus());
    } catch (error) {
      setProfilesFeedback(managerErrorMessage(error, "error.renameProfile"));
      console.error("Could not rename DSH profile", error);
    } finally {
      setActionBusy(false);
    }
  }

  async function onCloneProfile() {
    const item = managedItem();
    if ((!item?.exists && !item?.autoInitialize) || props.mutationBlocked() || actionBusy()) return;
    setActionBusy(true);
    setProfilesFeedback("");
    try {
      const result = await ManagerService.CloneProfile({profile: item.ref});
      setRenaming(false);
      props.onAdoptSnapshot(result.snapshot, result.profile);
      setProfilesFeedback(t("feedback.profileCloned", {profile: result.profile.name}));
    } catch (error) {
      setProfilesFeedback(managerErrorMessage(error, "error.cloneProfile"));
      console.error("Could not clone DSH profile", error);
    } finally {
      setActionBusy(false);
    }
  }

  async function onExportProfile() {
    const item = managedItem();
    if (!item?.exists || props.mutationBlocked() || exportInFlight()) return;
    setExportInFlight(true);
    setProfilesFeedback("");
    try {
      const file = await ManagerService.ExportProfile(item.ref);
      if (file) setProfilesFeedback(t("feedback.profileExported", {file}));
    } catch (error) {
      setProfilesFeedback(managerErrorMessage(error, "error.exportProfile"));
    } finally {
      setExportInFlight(false);
    }
  }

  async function onDeleteProfile() {
    const item = managedItem();
    if (!item?.deletable || props.mutationBlocked() || actionBusy()) return;
    if (!window.confirm(t("confirm.deleteProfile", {profile: profileLabel(item.ref)}))) return;
    setActionBusy(true);
    setProfilesFeedback("");
    try {
      const next = await ManagerService.DeleteProfile({profile: item.ref});
      props.onAdoptSnapshot(next);
      props.onShowList();
      setProfilesFeedback(t("feedback.profileDeleted", {profile: profileLabel(item.ref)}));
    } catch (error) {
      setProfilesFeedback(managerErrorMessage(error, "error.deleteProfile"));
      console.error("Could not delete DSH profile", error);
    } finally {
      setActionBusy(false);
    }
  }

  // Migration analysis & submission
  function applyMigrationAnalysis(analysis: AppProfileMigrationAnalysis) {
    setMigrateAnalysis(analysis);
    const pluginMap: Record<string, boolean> = {};
    for (const plugin of analysis.plugins ?? []) {
      pluginMap[plugin.package] = !plugin.alreadyInstalled;
    }
    setSelectedPlugins(pluginMap);
    const dataMap: Record<string, boolean> = {};
    for (const item of analysis.data ?? []) {
      if (!isMigrationDataKind(item.kind)) continue;
      dataMap[item.kind] =
        !item.covered && (item.kind === "patch" || item.kind === "sessions" || item.kind === "workspaces");
    }
    setSelectedData(dataMap);
  }

  async function analyzeMigrationSource(source: AppProfileMigrationSource) {
    const generation = ++migrationGeneration;
    setMigrateSource({...source});
    setMigrateAnalyzing(true);
    setMigrateAnalysis(undefined);
    setMigrateFeedback("");
    setSelectedPlugins({});
    setSelectedData({});
    try {
      let analysis = await ManagerService.AnalyzeAppProfileMigration(source);
      if (generation !== migrationGeneration) return;
      const available = analysis.profiles ?? [];
      if (available.length > 0) {
        const chosenProfile = source.profile || (available.includes("web") ? "web" : available[0]);
        setMigrateProfiles(available);
        if (!source.profile) {
          const selectedSource = {home: source.home, profile: chosenProfile};
          setMigrateSource(selectedSource);
          analysis = await ManagerService.AnalyzeAppProfileMigration(selectedSource);
          if (generation !== migrationGeneration) return;
        }
      } else {
        setMigrateProfiles([]);
        setMigrateSource({home: source.home, profile: ""});
      }
      applyMigrationAnalysis(analysis);
    } catch (error) {
      if (generation === migrationGeneration) {
        setMigrateFeedback(managerErrorMessage(error, "error.migrateAnalyze"));
        console.error("Could not analyze DSH profile migration", error);
      }
    } finally {
      if (generation === migrationGeneration) setMigrateAnalyzing(false);
    }
  }

  async function onStartDshImport() {
    if (!currentIsAppProfile() || props.hostStatus()?.state !== "Ready" || props.mutationBlocked()) {
      setProfilesFeedback(t("migrate.switchFirst"));
      return;
    }
    try {
      const start = await ManagerService.DefaultImportDirectory();
      const chosen = await StorageService.ChooseDirectory(start);
      if (!chosen) return;
      setMigrateSubmitting(false);
      setMigrateTitle(t("migrate.titleFolder", {path: chosen}));
      setMigrateProfiles([]);
      if (migrateDialogRef && !migrateDialogRef.open) migrateDialogRef.showModal();
      await analyzeMigrationSource({home: chosen, profile: ""});
    } catch (error) {
      setProfilesFeedback(managerErrorMessage(error, "error.migrateAnalyze"));
      console.error("Could not choose DSH import folder", error);
    }
  }

  const hasSelectedMigrationOption = () => {
    const analysis = migrateAnalysis();
    if (!analysis) return false;
    const pluginsChecked = (analysis.plugins ?? []).some(
      (plugin) => !plugin.alreadyInstalled && Boolean(selectedPlugins()[plugin.package]),
    );
    const dataChecked = (analysis.data ?? []).some(
      (item) => isMigrationDataKind(item.kind) && !item.covered && Boolean(selectedData()[item.kind]),
    );
    return pluginsChecked || dataChecked;
  };

  const migrateSubmitDisabled = () =>
    migrateSubmitting() ||
    migrateAnalyzing() ||
    !hasSelectedMigrationOption() ||
    !migrateSource() ||
    !currentIsAppProfile() ||
    props.hostStatus()?.state !== "Ready" ||
    props.mutationBlocked();

  async function onSubmitMigration() {
    const source = migrateSource();
    const analysis = migrateAnalysis();
    if (!source || !analysis || migrateSubmitDisabled()) return;
    const plugins = (analysis.plugins ?? [])
      .filter((plugin) => !plugin.alreadyInstalled && Boolean(selectedPlugins()[plugin.package]))
      .map((plugin) => plugin.package);
    const dataFlags = selectedData();
    const request = {
      source: {...source},
      plugins,
      patch: Boolean(dataFlags.patch),
      credentials: Boolean(dataFlags.credentials),
      sessions: Boolean(dataFlags.sessions),
      workspaces: Boolean(dataFlags.workspaces),
    };
    setMigrateSubmitting(true);
    setMigrateFeedback("");
    try {
      const result = await ManagerService.MigrateToAppProfile(request);
      migrateDialogRef?.close();
      setMigrateSource(undefined);
      props.onAdoptSnapshot(result.snapshot);
      const failures = result.report.failures ?? [];
      if (failures.length === 0) {
        setProfilesFeedback(t("feedback.profileMigrated"));
      } else {
        const items = failures.map((failure) => `${failure.item}: ${failure.message}`).join("; ");
        setProfilesFeedback(t("feedback.profileMigratedPartly", {items}));
      }
    } catch (error) {
      setMigrateFeedback(managerErrorMessage(error, "error.migrateProfile"));
      console.error("Could not migrate DSH profile", error);
    } finally {
      setMigrateSubmitting(false);
    }
  }

  const showingDetail = () => props.profileView() === "detail" && Boolean(managedItem());
  const visibleBackups = () => (showAllBackups() ? backups() : backups().slice(0, 5));
  const createdBackupMatchesSelected = () => {
    const created = createdBackup();
    const item = managedItem();
    return Boolean(
      created &&
        item &&
        created.profile.name === item.ref.name &&
        created.profile.dataDirectoryId === item.ref.dataDirectoryId,
    );
  };

  return (
    <>
      <Show when={!showingDetail()}>
        <div id="profile-list-view">
          <SettingsSection
            title={t("profiles.all")}
            trailing={
              <>
                <Button id="dsh-import" onClick={() => void onStartDshImport()}>
                  {t("action.importFromDsh")}
                </Button>
                <Button
                  id="backup-import"
                  disabled={
                    backupBusy() ||
                    props.mutationBlocked() ||
                    !(props.snapshot()?.current ?? props.snapshot()?.configured)
                  }
                  onClick={() => void onImportProfileBackup()}
                >
                  {t("backup.import")}
                </Button>
              </>
            }
          >
            <SettingsGroup>
              <div ref={profileListRef} id="manager-profiles" class="rows">
                <Show
                  when={profiles().length > 0}
                  fallback={
                    <p class="empty">{t(props.snapshot() ? "profiles.noProfiles" : "view.loading")}</p>
                  }
                >
                  <For each={profiles()}>
                    {(item) => {
                      const key = `${item.ref.dataDirectoryId}/${item.ref.name}`;
                      const label = profileLabel(item.ref);
                      return (
                        <div class="row">
                          <button
                            class="row-select row-drill"
                            type="button"
                            data-profile-key={key}
                            aria-label={t("profile.inspect", {profile: label})}
                            onClick={() => props.onSelectProfile(item.ref)}
                          >
                            <div class="row-main">
                              <strong>
                                {label}
                                <Show when={isCurrentProfile(item)}>
                                  <Tag>{t("profiles.current")}</Tag>
                                </Show>
                              </strong>
                              <span>
                                {t("profiles.pluginDetail", {
                                  count: item.pluginCount,
                                  plural: item.pluginCount === 1 ? "" : "s",
                                })}
                              </span>
                            </div>
                            <Icon name="chevron-right" />
                          </button>
                        </div>
                      );
                    }}
                  </For>
                </Show>
              </div>
            </SettingsGroup>
            <Show when={backupImportFeedback()}>
              <p id="backup-import-feedback" class="result" role="status">
                {backupImportFeedback()}
              </p>
            </Show>
            <Show when={profilesFeedback()}>
              <p class="result" role="status">
                {profilesFeedback()}
              </p>
            </Show>
          </SettingsSection>
        </div>
      </Show>

      <Show when={showingDetail() ? managedItem() : undefined}>
        {(item) => {
          const isCurrent = () => isCurrentProfile(item());
          const canRename = () => item().renamable && !isCurrent() && !props.mutationBlocked() && !actionBusy();
          return (
            <div id="manager-profile-detail" class="profile-detail">
              <Button
                id="profile-back-to-list"
                variant="quiet"
                class="back-link"
                onClick={() => {
                  props.onShowList();
                  const ref = props.managedProfile();
                  if (ref) {
                    const key = `${ref.dataDirectoryId}/${ref.name}`;
                    queueMicrotask(() => {
                      profileListRef
                        ?.querySelector<HTMLButtonElement>(`[data-profile-key="${CSS.escape(key)}"]`)
                        ?.focus({preventScroll: true});
                    });
                  }
                }}
              >
                <Icon name="chevron-left" />
                <span>{t("profiles.all")}</span>
              </Button>

              <section class="section" aria-labelledby="manager-selected-profile">
                <div class="section-head profile-head">
                  <h2 ref={selectedProfileHeadingRef} id="manager-selected-profile" class="detail-title" tabindex={-1}>
                    {profileLabel(item().ref)}
                  </h2>
                  <span id="manager-profile-scope-note" class="note">
                    {isCurrent() ? t("profiles.current") : ""}
                  </span>
                  <Show when={!isCurrent()}>
                    <Button
                      id="profile-switch"
                      disabled={!item().launchable || props.mutationBlocked()}
                      onClick={() => props.onSwitchToProfile(item().ref)}
                    >
                      {t("action.switchToProfile")}
                    </Button>
                  </Show>
                </div>

                <SettingsGroup class="profile-content">
                  <div class="row backup-summary-row">
                    <div class="row-main">
                      <strong>{t("backup.collection")}</strong>
                      <p id="backup-summary" role="status">
                        {backupSummaryText()}
                      </p>
                    </div>
                    <div class="row-trail">
                      <Button
                        id="backup-history-open"
                        disabled={!props.managedProfile()}
                        onClick={() => backupHistoryDialogRef?.showModal()}
                      >
                        {t("backup.history")}
                      </Button>
                      <Button
                        id="manager-profile-backup"
                        variant="primary"
                        disabled={!item().exists || props.mutationBlocked() || actionBusy()}
                        onClick={() => void onCreateBackup()}
                      >
                        {t("action.backup")}
                      </Button>
                    </div>
                  </div>
                  <div class="row">
                    <div class="row-main">
                      <strong>{t("profiles.plugins")}</strong>
                      <p id="profile-plugin-count">
                        {t("profiles.pluginCount", {
                          count: item().pluginCount,
                          plural: item().pluginCount === 1 ? "" : "s",
                        })}
                      </p>
                    </div>
                    <div class="row-trail">
                      <Show when={isCurrent()}>
                        <Button id="profile-plugins-link" onClick={() => props.onOpenPlugins()}>
                          {t("profiles.managePlugins")}
                        </Button>
                      </Show>
                    </div>
                  </div>
                </SettingsGroup>

                <Show when={createdBackupMatchesSelected() && createdBackup()}>
                  {(created) => (
                    <div id="profile-backup-result" class="profile-backup-result result">
                      <span id="profile-backup-message" role="status">
                        {backupOpenError() || t("feedback.profileBackedUp", {file: created().fileName})}
                      </span>
                      <Button
                        id="profile-backup-open"
                        variant="quiet"
                        size="compact"
                        disabled={backupBusy()}
                        onClick={() => void onOpenCreatedBackupFolder()}
                      >
                        {t("backup.open")}
                      </Button>
                    </div>
                  )}
                </Show>
              </section>

              <SettingsSection title={t("profiles.actions")}>
                <SettingsGroup>
                  <div class="row">
                    <div class="row-main">
                      <strong>{t("action.clone")}</strong>
                      <p>{t("profiles.clone.note")}</p>
                    </div>
                    <div class="row-trail">
                      <Button
                        id="manager-profile-clone"
                        disabled={(!item().exists && !item().autoInitialize) || props.mutationBlocked() || actionBusy()}
                        onClick={() => void onCloneProfile()}
                      >
                        {t("action.clone")}
                      </Button>
                    </div>
                  </div>

                  <div class="row">
                    <div class="row-main">
                      <strong>{t("action.export")}</strong>
                      <p>{t("profiles.export.note")}</p>
                    </div>
                    <div class="row-trail">
                      <Button
                        id="manager-profile-export"
                        disabled={!item().exists || props.mutationBlocked() || exportInFlight()}
                        onClick={() => void onExportProfile()}
                      >
                        {t("action.export")}
                      </Button>
                    </div>
                  </div>

                  <Show when={item().renamable && !renaming()}>
                    <div id="profile-rename-row" class="row">
                      <div class="row-main">
                        <strong>{t("action.rename")}</strong>
                        <p>{t("profiles.rename.note")}</p>
                      </div>
                      <div class="row-trail">
                        <Button
                          ref={renameStartRef}
                          id="profile-rename-start"
                          disabled={!canRename()}
                          onClick={() => {
                            setRenameValue(item().ref.name);
                            setRenaming(true);
                            queueMicrotask(() => {
                              renameInputRef?.focus();
                              renameInputRef?.select();
                            });
                          }}
                        >
                          {t("action.rename")}
                        </Button>
                      </div>
                    </div>
                  </Show>

                  <Show when={renaming()}>
                    <div id="profile-rename-controls" class="row profile-rename-controls">
                      <label class="field row-main">
                        <span>{t("profiles.name")}</span>
                        <input
                          ref={renameInputRef}
                          id="manager-profile-name"
                          type="text"
                          placeholder={t("placeholder.profileName")}
                          autocomplete="off"
                          value={renameValue()}
                          disabled={!canRename()}
                          onInput={(e) => setRenameValue(e.currentTarget.value)}
                          onKeyDown={(e) => {
                            if (e.key === "Escape") {
                              setRenaming(false);
                              queueMicrotask(() => renameStartRef?.focus());
                            }
                            if (e.key === "Enter" && canRename()) {
                              void onRenameSubmit();
                            }
                          }}
                        />
                      </label>
                      <div class="row-trail profile-rename-row">
                        <Button
                          id="profile-rename-cancel"
                          variant="quiet"
                          onClick={() => {
                            setRenaming(false);
                            queueMicrotask(() => renameStartRef?.focus());
                          }}
                        >
                          {t("common.cancel")}
                        </Button>
                        <Button
                          id="manager-profile-rename"
                          variant="primary"
                          disabled={!canRename()}
                          onClick={() => void onRenameSubmit()}
                        >
                          {t("action.save")}
                        </Button>
                      </div>
                    </div>
                  </Show>

                  <Show when={item().kind !== "app" && item().kind !== "built-in"}>
                    <div id="profile-delete-row" class="row">
                      <div class="row-main">
                        <strong>{t("action.delete")}</strong>
                        <p>{t("profiles.delete.note")}</p>
                      </div>
                      <div class="row-trail">
                        <Button
                          id="manager-profile-delete"
                          variant="danger"
                          disabled={!item().deletable || props.mutationBlocked() || actionBusy()}
                          onClick={() => void onDeleteProfile()}
                        >
                          {t("action.delete")}
                        </Button>
                      </div>
                    </div>
                  </Show>
                </SettingsGroup>

                <Show when={profileResult()}>
                  <p id="profile-result" class="result" role="status">
                    {profileResult()}
                  </p>
                </Show>
                <Show when={profilesFeedback()}>
                  <p class="result" role="status">
                    {profilesFeedback()}
                  </p>
                </Show>
              </SettingsSection>

              <dialog ref={backupHistoryDialogRef} id="backup-history-dialog" aria-labelledby="backup-history-title">
                <header class="dialog-head">
                  <h2 id="backup-history-title">
                    <span>{t("backup.collection")}</span>{" "}
                    <span id="backup-count">{backupsLoading() ? "" : String(backups().length)}</span>
                  </h2>
                  <Button id="backup-history-close" onClick={() => backupHistoryDialogRef?.close()}>
                    {t("startup.close")}
                  </Button>
                </header>
                <section id="profile-owned-backups" class="profile-restore">
                  <SettingsGroup>
                    <div id="profile-backups" class="rows">
                      <Show when={backupsLoading()}>
                        <p class="note">{t("view.loading")}</p>
                      </Show>
                      <Show when={!backupsLoading() && backups().length === 0 && !backupsError()}>
                        <p class="note">{t("backup.empty")}</p>
                      </Show>
                      <For each={visibleBackups()}>
                        {(backup) => (
                          <div class="row">
                            <span title={backup.fileName}>
                              {`${new Date(backup.createdAt).toLocaleString(locale(), {
                                year: "numeric",
                                month: "2-digit",
                                day: "2-digit",
                                hour: "2-digit",
                                minute: "2-digit",
                                hour12: false,
                              })} · ${Math.ceil(backup.size / 1024)} KB`}
                            </span>
                            <div class="row-trail">
                              <Button
                                class="button-secondary"
                                size="compact"
                                data-backup={backup.fileName}
                                aria-label={`${t("backup.restore")} · ${backup.fileName}`}
                                disabled={backupBusy() || props.mutationBlocked()}
                                onClick={() =>
                                  void runBackupAction(async () => {
                                    const res = await ManagerService.RestoreProfileBackup({
                                      dataDirectoryId: item().ref.dataDirectoryId,
                                      profileName: item().ref.name,
                                      fileName: backup.fileName,
                                    });
                                    handleRestored(res);
                                  })
                                }
                              >
                                {t("backup.restore")}
                              </Button>
                              <Button
                                variant="danger"
                                size="compact"
                                aria-label={`${t("action.delete")} · ${backup.fileName}`}
                                disabled={backupBusy() || props.mutationBlocked()}
                                onClick={() => {
                                  if (
                                    backupBusy() ||
                                    props.mutationBlocked() ||
                                    !window.confirm(t("backup.confirmDelete", {file: backup.fileName}))
                                  ) {
                                    return;
                                  }
                                  void runBackupAction(async () => {
                                    await ManagerService.DeleteProfileBackup(item().ref, backup.fileName);
                                    const created = createdBackup();
                                    if (
                                      created &&
                                      created.fileName === backup.fileName &&
                                      created.profile.name === item().ref.name &&
                                      created.profile.dataDirectoryId === item().ref.dataDirectoryId
                                    ) {
                                      setCreatedBackup(undefined);
                                    }
                                    await refreshBackups(item().ref);
                                  }, "backup.deleteError").then(() => backupRefreshRef?.focus({preventScroll: true}));
                                }}
                              >
                                {t("action.delete")}
                              </Button>
                            </div>
                          </div>
                        )}
                      </For>
                    </div>
                    <div class="row row-foot">
                      <Button
                        id="backup-open"
                        variant="quiet"
                        disabled={backupBusy() || props.mutationBlocked()}
                        onClick={() =>
                          void runBackupAction(async () => {
                            await ManagerService.OpenProfileBackups(item().ref);
                          }, "backup.openError")
                        }
                      >
                        {t("backup.open")}
                      </Button>
                      <Button
                        ref={backupRefreshRef}
                        id="backup-refresh"
                        variant="quiet"
                        disabled={backupBusy() || props.mutationBlocked()}
                        onClick={() => void refreshBackups(item().ref)}
                      >
                        {t("action.refresh")}
                      </Button>
                      <Show when={!showAllBackups() && backups().length > 5}>
                        <Button
                          id="backup-more"
                          variant="quiet"
                          class="actions-end"
                          onClick={() => setShowAllBackups(true)}
                        >
                          {t("action.showAll")}
                        </Button>
                      </Show>
                    </div>
                  </SettingsGroup>
                  <Show when={backupFeedback()}>
                    <p id="backup-feedback" class="result" role="status">
                      {backupFeedback()}
                    </p>
                  </Show>
                </section>
              </dialog>
            </div>
          );
        }}
      </Show>

      {/* Profile migration modal stays outside #manager-profile-detail so it opens from the profile list view */}
      <dialog ref={migrateDialogRef} id="profile-migrate-dialog" aria-labelledby="profile-migrate-title">
        <header class="dialog-head">
          <h2 id="profile-migrate-title">{migrateTitle()}</h2>
          <Button id="profile-migrate-close" onClick={() => migrateDialogRef?.close()}>
            {t("startup.close")}
          </Button>
        </header>
        <SettingsGroup>
          <Show when={migrateProfiles().length > 0}>
            <label id="profile-migrate-source-row" class="row field">
              <span>{t("migrate.profile")}</span>
              <select
                id="profile-migrate-source"
                value={migrateSource()?.profile ?? ""}
                onChange={(e) => {
                  const src = migrateSource();
                  if (!src) return;
                  void analyzeMigrationSource({home: src.home, profile: e.currentTarget.value});
                }}
              >
                <For each={migrateProfiles()}>{(name) => <option value={name}>{name}</option>}</For>
              </select>
            </label>
          </Show>

          <div id="profile-migrate-plugins" class="rows">
            <Show
              when={
                migrateAnalysis() &&
                (migrateAnalysis()!.plugins?.length ?? 0) === 0 &&
                (migrateAnalysis()!.data?.length ?? 0) === 0
              }
            >
              <div class="row">
                <div class="row-main">{t("migrate.nothing")}</div>
              </div>
            </Show>
            <For each={migrateAnalysis()?.plugins ?? []}>
              {(plugin) => {
                const label = `${plugin.package} ${plugin.version}`;
                const status = plugin.alreadyInstalled ? t("migrate.installed") : undefined;
                return (
                  <label class="row" aria-label={status ? `${label}, ${status}` : undefined}>
                    <div class="row-main">
                      <span>{label}</span>
                      <Show when={status}>
                        <span class="row-hint">{status}</span>
                      </Show>
                    </div>
                    <div class="row-trail">
                      <input
                        type="checkbox"
                        checked={Boolean(selectedPlugins()[plugin.package])}
                        disabled={plugin.alreadyInstalled}
                        data-profile-migration-option="true"
                        data-profile-migration-package={plugin.package}
                        onChange={(e) =>
                          setSelectedPlugins((prev) => ({...prev, [plugin.package]: e.currentTarget.checked}))
                        }
                      />
                    </div>
                  </label>
                );
              }}
            </For>
          </div>

          <div id="profile-migrate-data" class="rows">
            <For each={(migrateAnalysis()?.data ?? []).filter((item) => isMigrationDataKind(item.kind))}>
              {(item) => {
                const label =
                  item.kind === "patch"
                    ? t("migrate.patch", {count: item.count ?? 0})
                    : item.kind === "sessions"
                      ? t("migrate.sessions", {count: item.count ?? 0})
                      : item.kind === "workspaces"
                        ? t("migrate.workspaces", {count: item.count ?? 0})
                        : t("migrate.credentials");
                return (
                  <label class="row" aria-label={item.covered ? `${label}, ${t("migrate.covered")}` : undefined}>
                    <div class="row-main">
                      <span>{label}</span>
                      <Show when={item.kind === "patch"}>
                        <span class="row-hint">{t("migrate.patchHint")}</span>
                      </Show>
                      <Show when={item.covered}>
                        <span class="row-hint">{t("migrate.covered")}</span>
                      </Show>
                    </div>
                    <div class="row-trail">
                      <input
                        type="checkbox"
                        checked={Boolean(selectedData()[item.kind])}
                        disabled={item.covered}
                        data-profile-migration-option="true"
                        data-profile-migration-kind={item.kind}
                        onChange={(e) =>
                          setSelectedData((prev) => ({...prev, [item.kind]: e.currentTarget.checked}))
                        }
                      />
                    </div>
                  </label>
                );
              }}
            </For>
          </div>

          <div class="row row-foot">
            <Button
              id="profile-migrate-submit"
              variant="primary"
              disabled={migrateSubmitDisabled()}
              onClick={() => void onSubmitMigration()}
            >
              {t("action.import")}
            </Button>
          </div>
        </SettingsGroup>
        <Show when={migrateFeedback()}>
          <p id="profile-migrate-feedback" class="result" role="status">
            {migrateFeedback()}
          </p>
        </Show>
      </dialog>
    </>
  );
}
