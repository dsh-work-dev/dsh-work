import {createEffect, createSignal, Show} from "solid-js";
import {useLocale} from "../../../core/reactive/solid";
import {Button} from "../../../design-system/primitives/index";

export interface OperationLogState {
  operationId: string;
  lines: string[];
  size: number;
  lastStep: string;
  failed: boolean;
  visible: boolean;
}

export function createOperationLogState() {
  const [state, setState] = createSignal<OperationLogState>({
    operationId: "",
    lines: [],
    size: 0,
    lastStep: "",
    failed: false,
    visible: false,
  });

  function append(id: string, message: string, failed = false, stepKey?: string) {
    setState((prev) => {
      let next = prev;
      if (id !== prev.operationId) {
        next = {operationId: id, lines: [], size: 0, lastStep: "", failed: false, visible: false};
      }
      if (stepKey && stepKey === next.lastStep) return next;
      const lines = [...next.lines];
      let size = next.size;
      const time = new Date().toLocaleTimeString([], {hour12: false});
      for (const line of message.split(/\r?\n/)) {
        if (!line.trim()) continue;
        const entry = `${time}  ${line}`;
        lines.push(entry);
        size += entry.length + 1;
      }
      while (lines.length > 300 || size > 64 * 1024) {
        size -= (lines.shift()?.length ?? 0) + 1;
      }
      return {
        operationId: id,
        lines,
        size,
        lastStep: stepKey ?? next.lastStep,
        failed: failed || next.failed,
        visible: true,
      };
    });
  }

  function clear() {
    setState({
      operationId: "",
      lines: [],
      size: 0,
      lastStep: "",
      failed: false,
      visible: false,
    });
  }

  return {state, append, clear};
}

export function OperationLogView(props: {state: () => OperationLogState}) {
  const {t} = useLocale();
  const [copyStatus, setCopyStatus] = createSignal<"" | "copied" | "failed">("");
  let preRef: HTMLPreElement | undefined;
  let detailsRef: HTMLDetailsElement | undefined;
  let prevOpId = "";

  createEffect(
    () => props.state(),
    (s) => {
      if (s.operationId !== prevOpId) {
        prevOpId = s.operationId;
        setCopyStatus("");
        if (detailsRef) detailsRef.open = false;
      }
      if (s.failed && detailsRef) detailsRef.open = true;
      if (preRef) {
        const follow = preRef.scrollHeight - preRef.scrollTop - preRef.clientHeight < 40;
        if (follow) {
          queueMicrotask(() => {
            if (preRef) preRef.scrollTop = preRef.scrollHeight;
          });
        }
      }
    },
  );

  async function onCopy() {
    try {
      await navigator.clipboard.writeText(props.state().lines.join("\n"));
      setCopyStatus("copied");
    } catch {
      setCopyStatus("failed");
      preRef?.focus();
    }
  }

  return (
    <Show when={props.state().visible}>
      <details
        ref={detailsRef}
        class="operation-log"
        data-failed={String(props.state().failed)}
      >
        <summary>{t("logs.title")}</summary>
        <div class="operation-log-toolbar">
          <Button size="compact" class="button-secondary" onClick={() => void onCopy()}>
            {copyStatus() === "copied"
              ? t("logs.copied")
              : copyStatus() === "failed"
                ? t("logs.copyFailed")
                : t("logs.copy")}
          </Button>
        </div>
        <pre
          ref={preRef}
          tabindex={0}
          class="operation-log-output"
          aria-label={t("logs.title")}
        >
          {props.state().lines.join("\n")}
        </pre>
      </details>
    </Show>
  );
}
