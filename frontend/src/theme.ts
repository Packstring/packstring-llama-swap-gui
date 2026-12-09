// Appearance: System (follow Windows), Light or Dark. The choice is saved in
// settings.json through UIService; it is also kept in localStorage so the
// first paint already uses it. app.css keys the dark tokens off
// <html data-theme="dark">.

export type ThemePref = 'system' | 'light' | 'dark';

const KEY = 'packstring-theme';
const EVENT = 'packstring-theme';
const system = window.matchMedia('(prefers-color-scheme: dark)');

function normalize(value: unknown): ThemePref {
  return value === 'light' || value === 'dark' ? value : 'system';
}

function stored(): ThemePref {
  try {
    return normalize(localStorage.getItem(KEY));
  } catch {
    return 'system';
  }
}

let pref: ThemePref = stored();

/** Whether the page is drawn dark right now. */
export function isDark(): boolean {
  return pref === 'dark' || (pref === 'system' && system.matches);
}

function apply() {
  const dark = isDark();
  const root = document.documentElement;
  if (root.dataset.theme === (dark ? 'dark' : 'light')) return;
  root.dataset.theme = dark ? 'dark' : 'light';
  window.dispatchEvent(new CustomEvent<boolean>(EVENT, { detail: dark }));
}

/** The saved choice. */
export function themePref(): ThemePref {
  return pref;
}

/** Apply a choice; saving it in settings.json is the caller's job. */
export function setThemePref(value: unknown) {
  pref = normalize(value);
  try {
    localStorage.setItem(KEY, pref);
  } catch {
    /* the setting still applies for this session */
  }
  apply();
}

/** Call fn whenever the page switches between light and dark. */
export function onThemeChange(fn: (dark: boolean) => void): () => void {
  const handler = (e: Event) => fn((e as CustomEvent<boolean>).detail);
  window.addEventListener(EVENT, handler);
  return () => window.removeEventListener(EVENT, handler);
}

system.addEventListener('change', () => {
  if (pref === 'system') apply();
});

apply();
