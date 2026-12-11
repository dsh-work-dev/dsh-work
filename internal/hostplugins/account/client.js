function postShellMessage(payload) {
  const shellOrigin = window.parent && window.parent !== window ? window.location?.ancestorOrigins?.[0] : undefined;
  if (shellOrigin && shellOrigin !== 'null') window.parent.postMessage({version: 1, ...payload}, shellOrigin);
}

// The shell shows sign-out progress in its own localized, themed status line.
function showSignOutFeedback(state) {
  postShellMessage({type: 'dsh-work/account-signout', state});
}

async function finishSignOutFeedback(value) {
  if (value instanceof Response) {
    if (!value.ok) {
      showSignOutFeedback('error');
      return;
    }
    try { value = await value.clone().json(); } catch {
      showSignOutFeedback('error');
      return;
    }
  }
  const succeeded = value?.type === 'server-response' && value.result?.ok === true;
  showSignOutFeedback(succeeded ? 'success' : 'error');
}

function reportComponentReady(id) {
  postShellMessage({type: 'dsh-work/component-ready', id});
}

function installOnboardingBridge(ctx) {
  if (!('dshDesktop' in globalThis)) return;
  const hadPrevious = Object.prototype.hasOwnProperty.call(globalThis, 'dshOnboarding');
  const previous = globalThis.dshOnboarding;
  const onboarding = {
    setActive(active) {
      postShellMessage({type: 'dsh-work/onboarding-active', active: Boolean(active)});
    },
    async hasApiKey() {
      try {
        const config = ctx.remote?.config;
        if (typeof config?.get === 'function') {
          const value = await config.get();
          const key = value?.apiKey ?? value?.deepseek?.apiKey;
          if (typeof key === 'string' && key.trim() !== '') return true;
        }
      } catch { /* Fall back to false when config lookup is unavailable. */ }
      return false;
    },
  };
  globalThis.dshOnboarding = onboarding;
  ctx.effect(() => () => {
    if (globalThis.dshOnboarding !== onboarding) return;
    if (hadPrevious) globalThis.dshOnboarding = previous;
    else delete globalThis.dshOnboarding;
  });
}

// DSH's desktop account UI starts sign-in and waits; the desktop shell opens the
// authorization page. The URL exists only after the Host reaches waiting-browser,
// so follow the official account/watch stream, as DSH's own desktop shells do.
// @dsh-work/shell's link policy opens the window.open call in the system browser.
function openAccountSignIn(ctx) {
  if (!('dshDesktop' in globalThis)) return;
  ctx.inject(['remote', 'remote.account'], ctx => {
    const remote = ctx.remote, account = remote?.account;
    const signOut = account?.signOut;
    if (typeof signOut === 'function') {
      const wrappedSignOut = async (...args) => {
        showSignOutFeedback('pending');
        try {
          const result = await signOut.apply(account, args);
          void finishSignOutFeedback(result);
          return result;
        } catch (error) {
          void finishSignOutFeedback(false);
          throw error;
        }
      };
      try {
        account.signOut = wrappedSignOut;
        ctx.effect(() => () => { if (account.signOut === wrappedSignOut) account.signOut = signOut; });
      } catch { /* The generated Remote facade may be immutable. */ }
    }
    if (typeof account?.watch !== 'function' || typeof remote.$stream !== 'function') return;
    const stream = remote.$stream({name: 'dsh-work-account-browser', open: signal => account.watch(signal), ended: () => new Error('account stream ended')});
    ctx.effect(() => () => stream.dispose());
    // An attempt already waiting when the page connected was opened earlier.
    let connected = false;
    const seen = new Set();
    (async () => {
      for await (const frame of stream) {
        const value = frame.value;
        const attempt = value?.state?.attempt ?? value?.attempt;
        frame.accept?.();
        const first = !connected;
        connected = true;
        if (attempt?.phase !== 'waiting-browser' || typeof attempt.id !== 'string' || seen.has(attempt.id)) continue;
        seen.add(attempt.id);
        if (first || typeof attempt.authorizeUrl !== 'string' || !attempt.authorizeUrl.startsWith('https://')) continue;
        window.open(attempt.authorizeUrl, '_blank', 'noopener,noreferrer');
      }
    })().catch(() => {});
  });
}

window.__ModuleLoader__.load({id: '@dsh-work/account', factory: () => ({
  inject: [],
  apply(ctx) {
    reportComponentReady('account');
    installOnboardingBridge(ctx);
    openAccountSignIn(ctx);
  }
})});
