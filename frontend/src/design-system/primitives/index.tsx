import type {JSX} from "@solidjs/web";
import {Show} from "solid-js";
import {icon, type IconName} from "../../ui/icons";

export function Icon(props: {name: IconName; class?: string}) {
  const el = icon(props.name);
  if (props.class) el.classList.add(props.class);
  return el;
}

export function Button(
  props: JSX.ButtonHTMLAttributes<HTMLButtonElement> & {
    variant?: "default" | "primary" | "quiet" | "danger";
    size?: "default" | "compact" | "icon";
  },
) {
  const classes = () => {
    const list = ["button"];
    if (props.variant === "primary") list.push("button-primary");
    if (props.variant === "quiet") list.push("button-quiet");
    if (props.variant === "danger") list.push("button-danger");
    if (props.size === "compact") list.push("button-compact");
    if (props.size === "icon") list.push("button-icon");
    if (typeof props.class === "string" && props.class) list.push(props.class);
    return list.join(" ");
  };
  return (
    <button
      {...props}
      type={props.type ?? "button"}
      class={classes()}
    >
      {props.children}
    </button>
  );
}

export function SwitchControl(props: {
  id?: string;
  checked: boolean;
  disabled?: boolean;
  ariaLabel?: string;
  onChange: (checked: boolean) => void;
}) {
  return (
    <label class="switch">
      <input
        id={props.id}
        type="checkbox"
        role="switch"
        checked={props.checked}
        disabled={props.disabled}
        aria-label={props.ariaLabel}
        onChange={(e) => props.onChange(e.currentTarget.checked)}
      />
      <span class="switch-track" aria-hidden="true">
        <span class="switch-thumb" />
      </span>
    </label>
  );
}

export function Tag(props: {
  tone?: "default" | "strong" | "hollow";
  children: JSX.Element;
}) {
  const cls = () =>
    props.tone === "strong"
      ? "tag tag-strong"
      : props.tone === "hollow"
        ? "tag tag-hollow"
        : "tag";
  return <span class={cls()}>{props.children}</span>;
}

export function SettingsSection(props: {
  title?: string;
  trailing?: JSX.Element;
  description?: string;
  children: JSX.Element;
}) {
  return (
    <section class="section">
      <Show when={props.title || props.trailing}>
        <div class="section-head">
          <Show when={props.title}>
            <h2>{props.title}</h2>
          </Show>
          {props.trailing}
        </div>
      </Show>
      <Show when={props.description}>
        <p class="section-desc">{props.description}</p>
      </Show>
      {props.children}
    </section>
  );
}

export function SettingsGroup(props: {children: JSX.Element; class?: string}) {
  return <div class={props.class ? `group ${props.class}` : "group"}>{props.children}</div>;
}

export function SettingRow(props: {
  title: JSX.Element;
  detail?: JSX.Element;
  trail?: JSX.Element;
  nested?: boolean;
  foot?: boolean;
  class?: string;
}) {
  const cls = () => {
    const list = ["row"];
    if (props.nested) list.push("row-nested");
    if (props.foot) list.push("row-foot");
    if (typeof props.class === "string" && props.class) list.push(props.class);
    return list.join(" ");
  };
  return (
    <div class={cls()}>
      <div class="row-main">
        <strong>{props.title}</strong>
        <Show when={props.detail}>
          <p>{props.detail}</p>
        </Show>
      </div>
      <Show when={props.trail}>
        <div class="row-trail">{props.trail}</div>
      </Show>
    </div>
  );
}
