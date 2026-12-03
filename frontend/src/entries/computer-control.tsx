import {createEffect, createSignal, Show} from "solid-js";
import {render} from "@solidjs/web";
import {AutomationService} from "../../bindings/github.com/local/dsh-work/internal/desktopclient";
import {applyLocale, t} from "../core/i18n/index";
import {applyAppearance} from "../core/theme/appearance";
import {Button} from "../design-system/primitives/index";

type ControlState = Awaited<ReturnType<typeof AutomationService.GetComputerControl>>;

function ComputerControlApp() {
  const [state, setState] = createSignal<ControlState | undefined>(undefined);
  const [busy, setBusy] = createSignal(false);
  const [error, setError] = createSignal("");
  let loading = false;

  async function refresh() {
    if (loading) return;
    loading = true;
    try {
      const next = await AutomationService.GetComputerControl();
      applyLocale(next.locale);
      applyAppearance(next.appearance);
      setState(next);
      if (next.state.failure) setError(t("automation.computerAccess.cleanupFailed"));
    } catch {
      /* keep last state */
    } finally {
      loading = false;
    }
  }

  async function stop() {
    const use = state()?.state.use;
    if (!use || busy()) return;
    setBusy(true);
    try {
      await AutomationService.StopComputerUse(use.session, use.lifetime);
      setError("");
    } catch {
      setError(t("error.saveSettings"));
    } finally {
      setBusy(false);
      await refresh();
    }
  }

  createEffect(
    () => undefined,
    () => {
      void refresh();
      const timer = setInterval(() => void refresh(), 250);
      return () => clearInterval(timer);
    },
  );

  const use = () => state()?.state.use;
  const statusLine = () => {
    const u = use();
    const label = u?.stopping
      ? t("automation.computerAccess.stopping")
      : t(u?.running ? "automation.computerAccess.operating" : "automation.computerAccess.controlling");
    return u?.target?.app ? `${label} · ${u.target.app}` : label;
  };

  return (
    <main class="computer-control-shell computer-control" title={use()?.target?.title || use()?.title || ""}>
      <span class="computer-control-dot" data-active={String(Boolean(use()?.running))} aria-hidden="true" />
      <div class="computer-control-copy">
        <strong>DSH Work</strong>
        <span>{statusLine()}</span>
      </div>
      <Show when={error()}>
        <span class="note" role="status">
          {error()}
        </span>
      </Show>
      <Button variant="primary" disabled={busy() || !use()} onClick={() => void stop()}>
        {t("automation.access.stop")}
      </Button>
    </main>
  );
}

render(() => <ComputerControlApp />, document.getElementById("app")!);
