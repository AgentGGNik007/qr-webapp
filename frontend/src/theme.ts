import { useSyncExternalStore } from 'react';

export const themes = ['light', 'grey', 'dark', 'contrast'] as const;
export type Theme = (typeof themes)[number];
export const themeLabels: Record<Theme, string> = { light: 'Light', grey: 'Grey', dark: 'Dark', contrast: 'High Contrast' };

const storageKey = 'qr-webapp-theme';
const listeners = new Set<() => void>();
const isTheme = (v: unknown): v is Theme => themes.includes(v as Theme);

export function setTheme(theme: Theme) {
  document.documentElement.setAttribute('data-theme', theme);
  try { localStorage.setItem(storageKey, theme); } catch { /* privater Modus */ }
  listeners.forEach((l) => l());
}

export function initTheme() {
  let stored: string | null = null;
  try { stored = localStorage.getItem(storageKey); } catch { /* privater Modus */ }
  setTheme(isTheme(stored) ? stored : matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light');
}

export function useTheme(): Theme {
  return useSyncExternalStore(
    (l) => { listeners.add(l); return () => listeners.delete(l); },
    () => (document.documentElement.getAttribute('data-theme') as Theme) ?? 'dark',
  );
}
