import {createEffect, createSignal, Show} from "solid-js";
import {render} from "@solidjs/web";
import {AutomationService} from "../../bindings/github.com/local/dsh-work/internal/desktopclient";
import {applyLocale, t} from "../core/i18n/index";
import {applyAppearance} from "../core/theme/appearance";
import {Button, Icon} from "../design-system/primitives/index";

type ControlState = Awaited<ReturnType<typeof AutomationService.GetComputerControl>>;

function ComputerControlApp() {
  const [state, setState] = createSignal<ControlState | undefined>(undefined);
  const [busy, setBusy] = createSignal(false);
  const [error, setError] = createSignal("");
  const view = () => state()?.view;
  const use = () => state()?.state.use;
  const watching = () => Boolean(view()?.observing);
  const expanded = () => watching() && !view()?.collapsed;
  const stopping = () => view()?.stopping || use()?.stopping;
  const copy = (key: string) => state() ? t("computer.view." + key) : "";
  let loading = false, ready = "";

  async function refresh() {
    if (loading) return;
    loading = true;
    try {
      const next = await AutomationService.GetComputerControl();
      applyLocale(next.locale);
      applyAppearance(next.appearance);
      if (next.view?.id !== view()?.id) setError("");
      setState(next);
      if (next.state.failure) setError(t("automation.computerAccess.cleanupFailed"));
      const token = next.view?.readyToken;
      if (token && ready !== token) {
        ready = token;
        setTimeout(() => {
          if (view()?.readyToken === token && watching() && document.querySelector(".computer-control-actions .button-primary:not(:disabled)")) {
            void AutomationService.ComputerViewAction(token, "ready").catch(() => { ready = ""; });
          } else ready = "";
        }, 0);
      } else if (!token) ready = "";
    } catch {
      // The next refresh recovers after a transient read failure.
    } finally {
      loading = false;
    }
  }

  async function act(action: string) {
    const id = view()?.id;
    const active = use();
    if (!id && !(action === "stop" && active)) return;
    if (action === "stop") setBusy(true);
    try {
      setError("");
      if (id) await AutomationService.ComputerViewAction(id, action);
      else if (active) await AutomationService.StopComputerUse(active.session, active.lifetime);
    } catch {
      setError(copy("failed"));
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

  const statusLine = () => {
    if (stopping()) return t("automation.computerAccess.stopping");
    const target = view()?.app || use()?.target?.app;
    const action = view()?.action || use()?.action || "";
    const label = /click/i.test(action) ? copy("click")
      : /scroll/i.test(action) ? copy("scroll")
      : /drag/i.test(action) ? copy("drag")
      : /typeText|paste|computer_type/i.test(action) ? copy("typing")
      : /observe|screenshot|windowState/i.test(action) ? copy("inspect")
      : target ? copy("working") : t("automation.computerAccess.controlling");
    return target ? `${target} · ${label}` : label;
  };
  return (
    <main class="computer-control-shell computer-control" data-expanded={String(expanded())}>
      <header class="computer-control-header">
        <img src="/branding/agent-pointer.svg" width="36" height="35" alt="" draggable={false}/>
        <div class="computer-control-copy">
          <strong>DSH Work</strong>
          <span role="status" title={statusLine()}>{!expanded() && error() || statusLine()}</span>
        </div>
        <Show when={watching()}>
          <Button variant="quiet" size="icon" aria-label={copy(expanded() ? "fold" : "unfold")}
            title={copy(expanded() ? "fold" : "unfold")} onClick={() => void act("fold")}>
            <Show when={expanded()} fallback={<Icon name="square"/>}><Icon name="minus"/></Show>
          </Button>
        </Show>
      </header>
      <Show when={expanded()}>
        <section class="computer-control-progress">
          <strong>{view()?.title || view()?.app}</strong>
          <p role="status">{error() || view()?.summary || t("automation.computerAccess.controlling")}</p>
        </section>
      </Show>
      <div class="computer-control-actions">
        <Show when={expanded()}>
          <Button size="compact" variant="quiet" onClick={() => void act("reveal")}>{copy("show")}</Button>
        </Show>
        <Show when={view()?.dismissed && !watching()}>
          <Button size="icon" variant="quiet" title={copy("reopen")} aria-label={copy("reopen")} onClick={() => void act("expand")}>
            <Icon name="monitor"/>
          </Button>
        </Show>
        <Show when={view()?.canSwitch || watching()}>
          <Button size="compact" onClick={() => void act(watching() ? "return" : "observe")}>
            {copy(watching() ? "back" : "watch")}
          </Button>
        </Show>
        <Button variant="primary" size="compact" disabled={busy() || stopping() || !(view()?.id || use())} onClick={() => void act("stop")}>
          <Icon name="square"/>{view()?.id ? copy(view()?.official ? "cancel" : "stop") : t("automation.access.stop")}
        </Button>
      </div>
    </main>
  );
}

render(() => <ComputerControlApp />, document.getElementById("app")!);
