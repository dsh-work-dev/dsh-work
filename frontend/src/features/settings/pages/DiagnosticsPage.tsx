import {createEffect, createSignal, For, Show} from "solid-js";
import {DiagnosticsService, SettingsService} from "../../../../bindings/github.com/local/dsh-work/internal/desktopclient";
import type {Problem} from "../../../../bindings/github.com/local/dsh-work/internal/diagnostics/models";
import {useLocale} from "../../../core/reactive/solid";
import {copyReport, reportOnGitHub} from "../../../diagnostics";
import {problemActions, problemGroup, type ProblemAction} from "../../../diagnostics-model";
import {Button, SettingRow, SettingsGroup, SettingsSection, SwitchControl} from "../../../design-system/primitives/index";

const actionLabels: Record<ProblemAction, string> = {
  browser: "manager.browser",
  computer: "manager.computer",
  runtimes: "diagnostics.action.runtimes",
  restart: "diagnostics.action.restart",
  plugins: "diagnostics.action.plugins",
  profiles: "diagnostics.action.profiles",
  "data-directories": "diagnostics.action.dataDirectories",
  "check-updates": "diagnostics.action.checkUpdates",
};

export interface DiagnosticsPageProps {
  onOpenSection: (section: "runtimes" | "plugins" | "profiles" | "data-directories" | "browser" | "computer") => void;
  onRestart: () => Promise<unknown>;
  onCheckUpdates: () => void;
  onRegisterRefresh?: (refresh: () => Promise<void>) => void;
}

export function DiagnosticsPage(props: DiagnosticsPageProps) {
  const {t} = useLocale();
  const [problems, setProblems] = createSignal<Problem[]>([]);
  const [statusMessage, setStatusMessage] = createSignal("");
  const [feedback, setFeedback] = createSignal("");
  const [verboseLogging, setVerboseLogging] = createSignal(false);
  const [settingsLoaded, setSettingsLoaded] = createSignal(false);
  const [savingVerbose, setSavingVerbose] = createSignal(false);
  const [exporting, setExporting] = createSignal(false);

  async function refreshVerboseLogging() {
    setSavingVerbose(true);
    try {
      const settings = await SettingsService.GetSettings();
      setVerboseLogging(settings.verboseLogging);
      setSettingsLoaded(true);
    } catch {
      setSettingsLoaded(false);
    } finally {
      setSavingVerbose(false);
    }
  }

  async function refresh() {
    setStatusMessage(t("view.loading"));
    const problemsReq = DiagnosticsService.GetProblems();
    const settingsReq = refreshVerboseLogging();
    try {
      const list = (await problemsReq) ?? [];
      setProblems(list);
      setStatusMessage(list.length === 0 ? t("diagnostics.empty") : "");
    } catch {
      setProblems([]);
      setStatusMessage(t("diagnostics.loadFailed"));
    }
    await settingsReq;
  }

  createEffect(
    () => undefined,
    () => {
      props.onRegisterRefresh?.(refresh);
    },
  );

  async function saveVerboseLogging(requested: boolean) {
    const previous = verboseLogging();
    setVerboseLogging(requested);
    setSavingVerbose(true);
    try {
      const settings = await SettingsService.SetVerboseLogging(requested);
      setVerboseLogging(settings.verboseLogging);
      setSettingsLoaded(true);
      setFeedback("");
    } catch {
      setVerboseLogging(previous);
      setFeedback(t("diagnostics.verboseFailed"));
    } finally {
      setSavingVerbose(false);
    }
  }

  async function runAction(action: ProblemAction) {
    try {
      switch (action) {
        case "browser":
        case "computer":
        case "runtimes":
        case "plugins":
        case "profiles":
        case "data-directories":
          props.onOpenSection(action);
          break;
        case "restart":
          await props.onRestart();
          break;
        case "check-updates":
          props.onCheckUpdates();
          break;
      }
    } catch {
      setFeedback(t("diagnostics.actionFailed"));
    }
  }

  async function onCopyProblem(problem: Problem) {
    try {
      await copyReport(problem);
      setFeedback(t("common.copied"));
    } catch {
      setFeedback(t("common.copyFailed"));
    }
  }

  async function onReportProblem(problem: Problem) {
    try {
      await reportOnGitHub(problem);
      setFeedback(t("diagnostics.reportCopied"));
    } catch {
      setFeedback(t("diagnostics.actionFailed"));
    }
  }

  async function onOpenFolder() {
    try {
      await DiagnosticsService.OpenLogFolder();
    } catch {
      setFeedback(t("diagnostics.openFolderFailed"));
    }
  }

  async function onExportBundle() {
    setExporting(true);
    try {
      const result = await DiagnosticsService.ExportBundle();
      if (!result.path) return;
      const omitted = result.omitted?.length
        ? ` ${t("diagnostics.bundleOmitted", {files: result.omitted.join(", ")})}`
        : "";
      setFeedback(t("diagnostics.bundleSaved", {path: result.path}) + omitted);
    } catch {
      setFeedback(t("diagnostics.exportFailed"));
    } finally {
      setExporting(false);
    }
  }

  return (
    <>
      <SettingsSection title={t("diagnostics.recent")}>
        <Show when={statusMessage()}>
          <p id="diagnostics-status" class="note" role="status" aria-live="polite">
            {statusMessage()}
          </p>
        </Show>
        <Show when={problems().length > 0}>
          <div id="diagnostics-problems" class="group">
            <For each={problems()}>
              {(problem) => {
                const group = problemGroup(problem.code);
                const titleText = () =>
                  group === "browser" || group === "computer"
                    ? t(
                        `automation.failure.${
                          problem.code.endsWith("_NETWORK")
                            ? "network"
                            : problem.code.endsWith("_VERIFY")
                              ? "verify"
                              : "other"
                        }`,
                      )
                    : t(`diagnostics.group.${group}`);
                const metaText = () =>
                  new Date(problem.lastTime).toLocaleString() +
                  (problem.count > 1 ? ` · ${t("diagnostics.count", {count: problem.count})}` : "");
                return (
                  <details class="diagnostics-problem">
                    <summary>
                      <span class="diagnostics-problem-title">{titleText()}</span>
                      <span class="diagnostics-problem-meta">{metaText()}</span>
                    </summary>
                    <p class="note diagnostics-problem-detail">{`${problem.code} · ${problem.message}`}</p>
                    <div class="actions">
                      <For each={problemActions(group)}>
                        {(action) => (
                          <Button onClick={() => void runAction(action)}>{t(actionLabels[action])}</Button>
                        )}
                      </For>
                      <Button onClick={() => void onCopyProblem(problem)}>{t("diagnostics.copyReport")}</Button>
                      <Button variant="primary" onClick={() => void onReportProblem(problem)}>
                        {t("diagnostics.reportOnGitHub")}
                      </Button>
                    </div>
                  </details>
                );
              }}
            </For>
          </div>
        </Show>
      </SettingsSection>

      <SettingsSection title={t("diagnostics.tools")}>
        <SettingsGroup class="settings-list">
          <SettingRow
            title={t("diagnostics.verbose")}
            detail={t("diagnostics.verboseDetail")}
            trail={
              <SwitchControl
                id="settings-verbose-logging"
                checked={verboseLogging()}
                disabled={savingVerbose() || !settingsLoaded()}
                ariaLabel={t("diagnostics.verbose")}
                onChange={(checked) => void saveVerboseLogging(checked)}
              />
            }
          />
          <div class="row row-foot">
            <div class="row-trail">
              <Button id="diagnostics-open-folder" onClick={() => void onOpenFolder()}>
                {t("diagnostics.openLogFolder")}
              </Button>
              <Button id="diagnostics-export" disabled={exporting()} onClick={() => void onExportBundle()}>
                {t("diagnostics.exportBundle")}
              </Button>
            </div>
          </div>
        </SettingsGroup>
      </SettingsSection>

      <Show when={feedback()}>
        <p class="result" role="status" aria-live="polite">
          {feedback()}
        </p>
      </Show>
    </>
  );
}
