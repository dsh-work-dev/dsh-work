import {createEffect, createSignal, Show} from "solid-js";
import {render} from "@solidjs/web";
import {AutomationService} from "../../bindings/github.com/local/dsh-work/internal/desktopclient";
import {applyLocale, t} from "../core/i18n/index";
import {applyAppearance} from "../core/theme/appearance";
import {Button} from "../design-system/primitives/index";

type PanelState = Awaited<ReturnType<typeof AutomationService.GetBrowserPermission>>;

function PermissionApp() {
  const [panel, setPanel] = createSignal<PanelState | undefined>(undefined);
  const [busy, setBusy] = createSignal(false);
  const [error, setError] = createSignal("");

  let currentId = "";
  let loading = false;
  let renderRevision = 0;
  let reported = "";
  let reporting = "";
  let denyRef: HTMLButtonElement | undefined;
  let titleRef: HTMLHeadingElement | undefined;
  let bodyRef: HTMLParagraphElement | undefined;
  let targetRef: HTMLParagraphElement | undefined;
  let allowRef: HTMLButtonElement | undefined;

  const invalidate = () => {
    renderRevision++;
    reported = "";
  };

  async function reportRendered(request: string, revision: number) {
    if (reported === request || reporting === request) return;
    reporting = request;
    try {
      await document.fonts.ready;
      await new Promise<void>((r) => requestAnimationFrame(() => r()));
      await new Promise<void>((r) => requestAnimationFrame(() => r()));
      if (
        currentId !== request ||
        renderRevision !== revision ||
        busy() ||
        error() ||
        document.visibilityState !== "visible"
      ) {
        return;
      }
      const nodes = [titleRef, bodyRef, targetRef, denyRef, allowRef];
      if (
        !nodes.every((node) => {
          if (!node || ("disabled" in node && node.disabled) || node.hidden) return false;
          const r = node.getBoundingClientRect();
          return node.getClientRects().length > 0 && r.width > 0 && r.height > 0 && r.top >= 0 && r.bottom <= innerHeight;
        })
      ) {
        return;
      }
      await AutomationService.ReportBrowserPermissionRendered(request);
      if (currentId === request && renderRevision === revision) reported = request;
    } catch {
      /* retried on next render */
    } finally {
      if (reporting === request) reporting = "";
    }
  }

  async function refresh() {
    if (loading || busy()) return;
    loading = true;
    try {
      const next = await AutomationService.GetBrowserPermission();
      applyLocale(next.locale);
      applyAppearance(next.appearance);
      const nextId = next.computerRequest?.id ?? next.request?.id ?? "";
      const changed = currentId !== nextId;
      currentId = nextId;
      if (changed) {
        invalidate();
        setError("");
      }
      setPanel(next);
      if (changed && nextId) {
        requestAnimationFrame(() => denyRef?.focus());
      }
      const r = next.request;
      if (!next.computerRequest && r) {
        const expired = Date.parse(r.expires) <= Date.now();
        const connecting = r.phase === "connecting";
        if (expired || connecting) invalidate();
        else if (!error()) void reportRendered(r.id, renderRevision);
      }
    } catch {
      invalidate();
      setError(t("error.loadSettings"));
    } finally {
      loading = false;
    }
  }

  async function answer(choice: string) {
    if (!currentId || busy()) return;
    setBusy(true);
    try {
      await AutomationService.AnswerBrowserPermission(currentId, choice);
      setError("");
    } catch {
      setError(t("automation.access.expired"));
    } finally {
      setBusy(false);
      void refresh();
    }
  }

  createEffect(
    () => undefined,
    () => {
      const onKeyDown = (e: KeyboardEvent) => {
        if (e.key === "Escape") {
          e.preventDefault();
          void answer("deny");
        }
      };
      document.addEventListener("keydown", onKeyDown);
      void refresh();
      const timer = setInterval(() => void refresh(), 400);
      return () => {
        currentId = "";
        invalidate();
        clearInterval(timer);
        document.removeEventListener("keydown", onKeyDown);
      };
    },
  );

  const view = () => {
    const p = panel();
    const c = p?.computerRequest;
    if (c) {
      const expired = Date.parse(c.expires) <= Date.now();
      return {
        title: t("automation.computerAccess.title"),
        body: t("automation.computerAccess.body", {title: c.title}),
        target: `${c.target.app} · ${c.target.title}`,
        detail:
          t(`automation.computerAccess.level.${c.target.level}`) +
          (c.target.warning ? ` · ${t("automation.computerAccess.warning")}` : ""),
        denyLabel: t("automation.access.deny"),
        allowLabel: t("automation.access.allow"),
        alwaysLabel: t("automation.access.always"),
        showAllow: true,
        showAlways: true,
        disabled: expired || busy(),
      };
    }
    const r = p?.request;
    if (!r) {
      return {
        title: t("automation.permission.empty"),
        body: "",
        target: "",
        detail: "",
        denyLabel: t("automation.access.deny"),
        allowLabel: t("automation.access.allow"),
        alwaysLabel: t("automation.access.always"),
        showAllow: false,
        showAlways: false,
        disabled: true,
      };
    }
    const expired = Date.parse(r.expires) <= Date.now();
    const connecting = r.phase === "connecting";
    const embedded = r.browser === "embedded";
    const conversation = embedded && r.kind === "browser";
    return {
      title: t(
        connecting
          ? "automation.access.connecting"
          : r.kind === "action"
            ? "automation.permission.action"
            : r.kind === "site"
              ? "automation.access.siteTitle"
              : conversation
                ? "automation.access.embeddedTitle"
                : "automation.access.browserTitle",
      ),
      body:
        r.kind === "action"
          ? `${r.title} · ${t(`automation.access.category.${r.category}`)}`
          : t(
              r.kind === "site"
                ? "automation.access.siteBody"
                : conversation
                  ? "automation.access.embeddedBody"
                  : "automation.access.browserBody",
              {title: r.title},
            ),
      target:
        r.kind === "browser"
          ? embedded
            ? t("automation.access.embeddedBrowser")
            : `${r.browser === "edge" ? "Edge" : "Chrome"} · ${r.profile}`
          : r.site,
      detail:
        r.kind === "action"
          ? (r.action ?? "")
          : t(
              r.kind === "site"
                ? "automation.access.siteWarning"
                : conversation
                  ? "automation.access.embeddedWarning"
                  : "automation.access.warning",
            ),
      denyLabel: t(connecting ? "automation.browser.cancel" : "automation.access.deny"),
      allowLabel: t("automation.access.allow"),
      alwaysLabel: t("automation.access.always"),
      showAllow: !connecting,
      showAlways: Boolean(r.allowAlways) && !connecting,
      disabled: expired || busy(),
    };
  };

  return (
    <main class="permission-window browser-permission">
      <div class="permission-brand">
        <img src="/branding/dsh-work-appicon.png" alt="" />
        <span>DSH Work</span>
      </div>
      <section class="permission-card">
        <h1 ref={titleRef}>{view().title}</h1>
        <p ref={bodyRef}>{view().body}</p>
        <Show when={view().target}>
          <p ref={targetRef} class="permission-target mono">
            {view().target}
          </p>
        </Show>
        <Show when={view().detail}>
          <p class="note">{view().detail}</p>
        </Show>
        <Show when={error()}>
          <p class="result" role="alert">
            {error()}
          </p>
        </Show>
      </section>
      <div class="permission-actions actions">
        <Button
          id="browser-permission-deny"
          ref={denyRef}
          disabled={view().disabled}
          onClick={() => void answer("deny")}
        >
          {view().denyLabel}
        </Button>
        <Show when={view().showAlways}>
          <Button
            id="browser-permission-always"
            disabled={view().disabled}
            onClick={() => void answer("always")}
          >
            {view().alwaysLabel}
          </Button>
        </Show>
        <Show when={view().showAllow}>
          <Button
            id="browser-permission-allow"
            ref={allowRef}
            variant="primary"
            disabled={view().disabled}
            onClick={() => void answer("allow")}
          >
            {view().allowLabel}
          </Button>
        </Show>
      </div>
    </main>
  );
}

render(() => <PermissionApp />, document.getElementById("app")!);
