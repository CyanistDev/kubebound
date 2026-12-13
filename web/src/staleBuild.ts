// After an update, a tab opened before it still asks for page files of the previous build, which are gone.
// loadPage reloads the whole page once (the new index.html names the new files); a second failure within a
// minute is a real problem and reaches the page's error box, so it can never loop.

const KEY = "kubebound.staleReload";
const WINDOW_MS = 60_000;

interface Env {
  reload: () => void;
  storage: { getItem(key: string): string | null; setItem(key: string, value: string): void };
  now: () => number;
}

const browser: Env = {
  reload: () => window.location.reload(),
  storage: {
    getItem: (key) => window.sessionStorage.getItem(key),
    setItem: (key, value) => window.sessionStorage.setItem(key, value),
  },
  now: () => Date.now(),
};

// Chrome/Edge, Firefox and Safari word a missing module file differently.
export function isStaleBuildError(error: unknown): boolean {
  const message = error instanceof Error ? error.message : String(error);
  return /dynamically imported module|Importing a module script failed/i.test(message);
}

export function loadPage<T>(load: () => Promise<T>, env: Env = browser): Promise<T> {
  return load().catch((error: unknown) => {
    const last = Number(env.storage.getItem(KEY) ?? 0);
    if (!isStaleBuildError(error) || env.now() - last < WINDOW_MS) throw error;
    env.storage.setItem(KEY, String(env.now()));
    env.reload();
    return new Promise<T>(() => {}); // the page is going away; keep the spinner until it does
  });
}
