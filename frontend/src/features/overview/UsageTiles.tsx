import {createMemo, For, Show} from "solid-js";
import {clamp, known, tileTitle} from "./format";
import {EmptyState, type OverviewTileContext} from "./ConversationTiles";

export function CostTile(props: {ctx: OverviewTileContext}) {
  const {t, fmt} = props.ctx;
  const cost = () => props.ctx.data().cost;

  return (
    <Show when={cost()} fallback={<EmptyState message={t("overview.noData")} />}>
      {(c) => {
        const spentKnown = () => known(c().spent);
        const balanceKnown = () => known(c().balance);
        const tokensOnly = () => !spentKnown() && !balanceKnown() && known(c().tokens);
        const big = () =>
          spentKnown()
            ? fmt.money(c().spent, c().currency)
            : balanceKnown()
              ? fmt.money(c().balance, c().currency)
              : tokensOnly()
                ? fmt.num(c().tokens, true)
                : fmt.money(c().balance, c().currency);
        const caption = () =>
          spentKnown()
            ? t("overview.cost.spent", {period: fmt.periodLabel()})
            : balanceKnown()
              ? t("overview.cost.balance")
              : tokensOnly()
                ? `${fmt.periodLabel()} · tokens`
                : t("overview.cost.balance");
        return (
          <div class="dash-cost">
            <div class="dash-big">{big()}</div>
            <span class="dash-label">{caption()}</span>
            <div class="dash-cost-rows">
              <Show when={known(c().tokens) && !tokensOnly()}>
                <span>{t("overview.cost.tokens", {period: fmt.periodLabel(), tokens: fmt.num(c().tokens, true)})}</span>
              </Show>
              <Show when={spentKnown() && known(c().balance)}>
                <span>
                  {t("overview.cost.balance")} <b>{fmt.money(c().balance, c().currency)}</b>
                </span>
              </Show>
              <Show when={known(c().runwaySeconds)}>
                <span>{t("overview.cost.runway", {duration: fmt.duration(c().runwaySeconds)})}</span>
              </Show>
            </div>
            <Show when={known(c().consumedFraction)}>
              <div class="dash-progress">
                <i style={{width: `${clamp((c().consumedFraction ?? 0) * 100)}%`}} />
              </div>
            </Show>
          </div>
        );
      }}
    </Show>
  );
}

export function TokensTile(props: {ctx: OverviewTileContext}) {
  const {t, fmt} = props.ctx;
  const data = () => props.ctx.data();

  const chart = createMemo(() => {
    const buckets = data().hourlyTokens;
    if (!buckets?.length) return null;
    const now = Date.parse(data().now || new Date().toISOString());
    const shift = -new Date(now).getTimezoneOffset() * 60000;
    const start = new Date(now + shift);
    start.setUTCHours(0, 0, 0, 0);
    const daily = data().period === "week" || data().period === "month";
    if (data().period === "week") start.setUTCDate(start.getUTCDate() - ((start.getUTCDay() + 6) % 7));
    if (data().period === "month") start.setUTCDate(1);
    const end = new Date(start);
    if (data().period === "month") end.setUTCMonth(end.getUTCMonth() + 1);
    else end.setUTCDate(end.getUTCDate() + (data().period === "week" ? 7 : 1));
    const step = daily ? 86400000 : 3600000;
    const slots = (end.getTime() - start.getTime()) / step;
    const label = new Intl.DateTimeFormat(fmt.locale(), {
      timeZone: "UTC",
      ...(daily ? {month: "short", day: "numeric"} : {hour: "2-digit", minute: "2-digit"}),
    });
    const at = (index: number) => label.format(start.getTime() + index * step);
    const counts = new Map<number, {cacheHit: number; cacheMiss: number; output: number}>();
    for (const b of buckets) {
      const time = Date.parse(b.at);
      const index = Math.floor((time + shift - start.getTime()) / step);
      if (!known(index) || index < 0 || index >= slots || time > now) continue;
      const totals = counts.get(index) ?? {cacheHit: 0, cacheMiss: 0, output: 0};
      totals.cacheHit += b.cacheHit;
      totals.cacheMiss += b.cacheMiss;
      totals.output += b.output;
      counts.set(index, totals);
    }
    if (!counts.size) return null;
    const max = Math.max(...Array.from(counts.values(), (b) => b.cacheHit + b.cacheMiss + b.output));
    const bars = Array.from(counts.entries()).map(([index, b]) => ({
      index,
      tip: `${at(index)} · ${t("overview.tokens.hit")} ${fmt.num(b.cacheHit, true)} · ${t("overview.tokens.miss")} ${fmt.num(b.cacheMiss, true)} · ${t("overview.tokens.output")} ${fmt.num(b.output, true)}`,
      hit: `${(b.cacheHit / (max || 1)) * 100}%`,
      miss: `${(b.cacheMiss / (max || 1)) * 100}%`,
      out: `${(b.output / (max || 1)) * 100}%`,
    }));
    return {daily, slots, max, bars, startLabel: at(0), endLabel: at(slots - 1)};
  });

  return (
    <Show when={chart()} fallback={<EmptyState message={t("overview.noData")} />}>
      {(c) => (
        <>
          <div class="dash-token-head">
            <div class="dash-token-legend">
              <span class="hit">{t("overview.tokens.hit")}</span>
              <span class="miss">{t("overview.tokens.miss")}</span>
              <span class="out">{t("overview.tokens.output")}</span>
            </div>
            <span class="dash-label">
              {t(c().daily ? "overview.tokens.peakDay" : "overview.tokens.peak", {value: fmt.num(c().max, true)})}
            </span>
          </div>
          <div
            class={`dash-token-bars ${c().daily ? "dash-token-daily" : ""}`}
            style={{"--dash-token-slots": String(c().slots)}}
            role="img"
            aria-label={tileTitle(data(), "tokens", t)}
          >
            <For each={c().bars}>
              {(bar) => (
                <div style={{"grid-column": String(bar.index + 1)}} title={bar.tip}>
                  <i class="dash-hit" style={{height: bar.hit}} />
                  <i class="dash-miss" style={{height: bar.miss}} />
                  <i class="dash-output" style={{height: bar.out}} />
                </div>
              )}
            </For>
          </div>
          <div class="dash-time-axis">
            <span>{c().startLabel}</span>
            <span>{c().endLabel}</span>
          </div>
        </>
      )}
    </Show>
  );
}

export function ModelsTile(props: {ctx: OverviewTileContext}) {
  const {t, fmt} = props.ctx;
  const data = () => props.ctx.data();
  const hasAny = () => !!data().models || known(data().cacheHitRate);
  const maxTokens = createMemo(() => Math.max(...(data().models ?? []).map((m) => m.tokens), 1));
  const topModels = createMemo(() => (data().models ?? []).slice(0, 4));

  return (
    <Show when={hasAny()} fallback={<EmptyState message={t("overview.noData")} />}>
      <div class="dash-donut-models">
        <div class="dash-donut">
          <svg viewBox="0 0 90 90">
            <circle class="dash-track" cx="45" cy="45" r="35" />
            <circle
              class="dash-donut-value"
              cx="45"
              cy="45"
              r="35"
              pathLength="100"
              stroke-dasharray={`${known(data().cacheHitRate) ? clamp((data().cacheHitRate ?? 0) * 100) : 0} 100`}
            />
          </svg>
          <strong>{fmt.percent(data().cacheHitRate)}</strong>
          <small>{t("overview.models.hitRate")}</small>
        </div>
        <div class="dash-model-list">
          <Show when={topModels().length > 0} fallback={<EmptyState message={t("overview.noData")} />}>
            <For each={topModels()}>
              {(m, i) => (
                <div class="dash-model">
                  <div class="dash-model-label">
                    <span title={m.name}>{m.name.split("/").pop()}</span>
                    <span>
                      {fmt.num(m.tokens, true)}
                      {known(m.cost) ? ` · ${fmt.money(m.cost, m.currency)}` : ""}
                    </span>
                  </div>
                  <div class={`dash-progress dash-model-${i()}`}>
                    <i style={{width: `${(m.tokens / maxTokens()) * 100}%`}} />
                  </div>
                </div>
              )}
            </For>
          </Show>
          <Show when={known(data().cacheDelta)}>
            <span class={`dash-label ${(data().cacheDelta ?? 0) >= 0 ? "dash-positive" : "dash-negative"}`}>
              {t("overview.models.delta", {
                value: `${(data().cacheDelta ?? 0) >= 0 ? "+" : "−"}${fmt.num(Math.abs(data().cacheDelta ?? 0) * 100)} pp`,
              })}
            </span>
          </Show>
        </div>
      </div>
    </Show>
  );
}
