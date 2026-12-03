import {createSignal, onCleanup} from "solid-js";
import {fetchCapabilities, subscribeCapabilities, type Capabilities} from "../capabilities";
import {currentLocale, subscribeLocale, t as translate, type Locale} from "../i18n/index";
import {currentAppearance, subscribeAppearance, type AppearanceState} from "../theme/appearance";

let cachedCapabilities: Capabilities | undefined;
let capabilitiesSubscribed = false;
const capabilityListeners = new Set<(next: Capabilities) => void>();

function ensureCapabilitiesFeed() {
  if (capabilitiesSubscribed) return;
  capabilitiesSubscribed = true;
  subscribeCapabilities((next) => {
    cachedCapabilities = next;
    for (const listener of capabilityListeners) listener(next);
  });
  void fetchCapabilities()
    .then((next) => {
      cachedCapabilities = next;
      for (const listener of capabilityListeners) listener(next);
    })
    .catch(() => {
      // Unbound browser preview or transient startup error: leave undefined.
    });
}

export function useCapabilities() {
  ensureCapabilitiesFeed();
  const [capabilities, setCapabilities] = createSignal<Capabilities | undefined>(cachedCapabilities);
  const listener = (next: Capabilities) => setCapabilities(next);
  capabilityListeners.add(listener);
  onCleanup(() => capabilityListeners.delete(listener));
  return capabilities;
}

export function useLocale() {
  const [locale, setLocale] = createSignal<Locale>(currentLocale());
  const unsub = subscribeLocale((next) => setLocale(next));
  onCleanup(unsub);
  const t = (key: string, params?: Record<string, string | number>) => {
    void locale();
    return translate(key, params);
  };
  return {locale, t};
}

export function useAppearance() {
  const [appearance, setAppearance] = createSignal<AppearanceState>(currentAppearance());
  const unsub = subscribeAppearance((next) => setAppearance(next));
  onCleanup(unsub);
  return appearance;
}
