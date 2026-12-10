import { ref } from 'vue';

export type ThemeMode = 'auto' | 'dark' | 'light';

const STORAGE_KEY = 'sonictag-theme';

function readInitialTheme(): ThemeMode {
  if (typeof window === 'undefined') return 'auto';
  const saved = window.localStorage.getItem(STORAGE_KEY);
  if (saved === 'auto' || saved === 'light' || saved === 'dark') return saved;
  return 'auto';
}

const theme = ref<ThemeMode>(readInitialTheme());

function resolveIsDark(mode: ThemeMode): boolean {
  if (mode === 'dark') return true;
  if (mode === 'light') return false;
  if (typeof window === 'undefined') return true;
  return window.matchMedia('(prefers-color-scheme: dark)').matches;
}

function applyTheme(mode: ThemeMode) {
  theme.value = mode;
  if (typeof document !== 'undefined') {
    document.documentElement.classList.toggle('dark', resolveIsDark(mode));
  }
  if (typeof window !== 'undefined') {
    window.localStorage.setItem(STORAGE_KEY, mode);
  }
}

// Sync initial state and watch OS color scheme when in 'auto' mode
applyTheme(theme.value);

if (typeof window !== 'undefined') {
  const mq = window.matchMedia('(prefers-color-scheme: dark)');
  mq.addEventListener('change', () => {
    if (theme.value === 'auto') {
      document.documentElement.classList.toggle('dark', mq.matches);
    }
  });
}

export function useTheme() {
  return {
    theme,
    setTheme: applyTheme,
  };
}
