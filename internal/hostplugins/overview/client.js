// The public sidebar slot owns only an icon; its surrounding native button
// normally selects a registered DSH main panel. This entry opens a Host surface
// instead, so capture that one button's activation before DSH selects a panel.
window.__ModuleLoader__.load({id: '@dsh-work/overview', factory: require => {
  const React = require('react');
  return {inject: ['slots', 'layout', 'sessions', 'locale'], apply(ctx) {
    const origin = window.parent !== window ? window.location?.ancestorOrigins?.[0] : undefined;
    if (!origin) return;
    const send = (type, extra = {}) => window.parent.postMessage({version: 1, type, ...extra}, origin);
    // pending/running come from DSH's own session status store; only offline comes from the Host.
    let badge = {pending: 0, running: false, offline: false}, open = false, button, column, resize;
    let reported = '';
    const listeners = new Set();
    const label = () => ({en: 'Overview', 'ja-JP': '概要'}[ctx.locale.getSnapshot?.()?.active] ?? '概览');
    const sidebarWidth = () => Math.max(0, Math.round(column?.getBoundingClientRect().right ?? 0));
    const geometry = () => send('dsh-work/overview-geometry', {sidebarWidth: sidebarWidth()});
    const close = () => { if (open) { open = false; refresh(); send('dsh-work/close-overview'); } };
    const refresh = () => {
      if (button) {
        const suffix = badge.pending ? ` (${badge.pending})` : badge.offline ? ' (!)' : '';
        button.setAttribute('aria-label', label() + suffix);
        if (open) button.setAttribute('aria-current', 'page'); else button.removeAttribute('aria-current');
        button.style.backgroundColor = open ? 'var(--dsw-alias-interactive-bg-hover)' : '';
      }
      for (const listener of listeners) listener();
    };
    const activate = event => {
      event.preventDefault(); event.stopImmediatePropagation();
      open = true; refresh(); send('dsh-work/open-overview', {sidebarWidth: sidebarWidth()});
    };
    // Public stores cover navigation changes. The local column capture also
    // handles reselecting an already-current session, which changes no store.
    const columnClick = event => {
      if (!button?.contains(event.target) && event.target.closest?.('button,a,[role="button"],[role="treeitem"][aria-selected]')) close();
    };
    const detach = () => {
      button?.removeEventListener('click', activate, true);
      column?.removeEventListener('click', columnClick, true);
      resize?.disconnect(); resize = undefined; button = column = undefined;
    };
    const bind = node => {
      detach();
      if (!node) return;
      button = node.closest('button');
      column = button?.closest('nav')?.parentElement;
      button?.addEventListener('click', activate, true);
      column?.addEventListener('click', columnClick, true);
      if (column) { resize = new ResizeObserver(geometry); resize.observe(column); }
      refresh(); geometry();
    };
    // The status store maps session id to {running, pendingInteraction, completionUnread}.
    const statusSelector = value => value;
    function StatusReporter({useSessionStatus}) {
      const statuses = useSessionStatus(statusSelector);
      React.useEffect(() => {
        let pending = 0, running = false;
        const entries = typeof statuses?.values === 'function' ? statuses.values() : Object.values(statuses ?? {});
        for (const entry of entries) {
          if (entry?.pendingInteraction !== null && entry?.pendingInteraction !== undefined && String(entry.pendingInteraction).trim() !== '') pending++;
          else if (entry?.running === true) running = true;
        }
        const key = `${pending}/${running}`;
        if (key === reported) return;
        reported = key;
        badge = {...badge, pending, running}; refresh();
        send('dsh-work/overview-activity', {pending, running});
      }, [statuses]);
      return null;
    }
    function Icon({size = 16, useSessionStatus}) {
      const state = React.useSyncExternalStore(listener => { listeners.add(listener); return () => listeners.delete(listener); }, () => badge);
      const live = state.running && !state.pending && !state.offline;
      // Lucide LayoutDashboard v1.48.0, ISC; shape data from the app's pinned
      // lucide package (dist/esm/icons/layout-dashboard.mjs).
      return React.createElement('span', {ref: bind, style: {position: 'relative', display: 'inline-flex'}},
        typeof useSessionStatus === 'function' && React.createElement(StatusReporter, {useSessionStatus}),
        React.createElement('svg', {className: live ? 'dsh-work-overview-live' : undefined, width: size, height: size, viewBox: '0 0 24 24', fill: 'none', stroke: 'currentColor', strokeWidth: 1.75, strokeLinecap: 'round', strokeLinejoin: 'round', 'aria-hidden': true},
          ...[[7, 9, 3, 3], [7, 5, 14, 3], [7, 9, 14, 12], [7, 5, 3, 16]].map(([width, height, x, y], i) => React.createElement('rect', {key: i, className: live ? `dsh-work-overview-tile dsh-work-overview-tile-${i}` : undefined, width, height, x, y, rx: 1}))),
        (state.pending > 0 || state.offline) && React.createElement('span', {
          style: {position: 'absolute', left: '62%', top: '-5px', minWidth: '14px', textAlign: 'center', borderRadius: '8px', padding: '0 3px',
            fontSize: '10px', lineHeight: '14px', background: state.offline && !state.pending ? 'var(--dsw-alias-state-error-primary)' : 'var(--dsw-alias-label-primary)', color: 'var(--dsw-specific-sidebar-fill)'}
        }, state.pending > 0 ? String(Math.min(state.pending, 999)) : '!'));
    }
    const receive = event => {
      if (event.source !== window.parent || event.origin !== origin || event.data?.version !== 1) return;
      const d = event.data;
      if (d.type === 'dsh-work/overview-badge') {
        if (typeof d.offline !== 'boolean') return;
        badge = {...badge, offline: d.offline}; refresh();
      }
      if (d.type === 'dsh-work/overview-closed') { open = false; refresh(); }
      if (d.type === 'dsh-work/overview-opened') { open = true; refresh(); }
    };
    window.addEventListener('message', receive);
    // DSH forwards every root layout-store update through this subscription,
    // including viewport/column geometry. Only panel identity is navigation.
    let currentPanel = ctx.layout.panelInfo.getSnapshot().activePanelId;
    const unsubPanel = ctx.layout.panelInfo.subscribe(() => {
      const next = ctx.layout.panelInfo.getSnapshot().activePanelId;
      if (next !== currentPanel) { currentPanel = next; close(); }
    });
    let currentSession = selectedSession();
    let hasMainSession = currentSession !== undefined;
    function selectedSession() { return Object.values(ctx.sessions.list.getSnapshot().byId ?? {}).find(s => (s.retainedBy?.mainView ?? 0) > 0)?.id; }
    const unsubSessions = ctx.sessions.list.subscribe(() => {
      const next = selectedSession();
      if (next === currentSession) return;
      currentSession = next;
      // DSH asynchronously restores the first mainView selection after its
      // workspace and session catalogs load. That does not navigate away from
      // a Host overview opened before the Worker finished starting.
      if (hasMainSession) close();
      else if (next !== undefined) hasMainSession = true;
    });
    const css = document.createElement('style');
    css.textContent = [
      '@keyframes dsh-work-overview-tile{',
      '0%,62%,100%{fill:currentColor;fill-opacity:0;stroke-opacity:.52;transform:scale(1)}',
      '20%{fill:currentColor;fill-opacity:.36;stroke-opacity:1;transform:scale(1.07)}',
      '42%{fill:currentColor;fill-opacity:.12;stroke-opacity:.82;transform:scale(1)}',
      '}',
      '.dsh-work-overview-live{overflow:visible;color:var(--dsw-alias-accent-primary,var(--dsw-alias-state-info-primary,currentColor))}',
      '.dsh-work-overview-tile{transform-box:fill-box;transform-origin:center;animation:dsh-work-overview-tile 2.1s cubic-bezier(.4,0,.2,1) infinite}',
      '.dsh-work-overview-tile-0{animation-delay:0s}',
      '.dsh-work-overview-tile-1{animation-delay:.22s}',
      '.dsh-work-overview-tile-2{animation-delay:.44s}',
      '.dsh-work-overview-tile-3{animation-delay:.66s}',
      '@media(prefers-reduced-motion:reduce){.dsh-work-overview-tile{animation:none;fill:currentColor;fill-opacity:.18;stroke-opacity:1}}'
    ].join('');
    document.head.append(css);
    ctx.slots.inject('sidebar.panellist', () => ctx.slots.register({name: 'sidebar.panellist', id: 'dsh-work-overview', order: -100, label}, Icon));
    ctx.effect(() => () => { detach(); window.removeEventListener('message', receive); unsubPanel?.(); unsubSessions?.(); css.remove(); listeners.clear(); });
    send('dsh-work/component-ready', {id: 'overview'});
  }};
}});
