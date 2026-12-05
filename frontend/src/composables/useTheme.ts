import { readonly, ref } from 'vue'

type Theme = 'light' | 'dark'
// Only an explicit selection in GanglAPI persists under this key. The legacy
// generic "theme" key can predate the dark default or belong to another app.
// Keep this in sync with public/theme-init.js, which runs before the app loads.
const THEME_PREFERENCE_KEY = 'ganglapi.theme.preference'
const isDark = ref(true)
let preference: Theme | null = null
let stopSync: (() => void) | undefined
let transitionTimer: ReturnType<typeof setTimeout> | undefined

function readPreference(): Theme | null {
  try {
    const value = localStorage.getItem(THEME_PREFERENCE_KEY)
    return value === 'light' || value === 'dark' ? value : null
  } catch { return null }
}

function applyTheme(dark: boolean) {
  isDark.value = dark
  document.documentElement.classList.toggle('dark', dark)
  document.documentElement.dataset.theme = dark ? 'dark' : 'light'
  document.documentElement.style.colorScheme = dark ? 'dark' : 'light'
}

/** One theme owner for the entire app; route mounts never reapply stale preferences. */
export function initializeTheme(): () => void {
  if (stopSync) return stopSync
  if (typeof window === 'undefined') return () => undefined
  preference = readPreference()
  const sync = () => applyTheme(preference !== 'light')
  sync()
  const onStorage = (event: StorageEvent) => {
    if (event.key !== THEME_PREFERENCE_KEY && event.key !== null) return
    preference = readPreference()
    sync()
  }
  window.addEventListener('storage', onStorage)
  stopSync = () => {
    window.removeEventListener('storage', onStorage)
    clearTimeout(transitionTimer)
    document.documentElement.classList.remove('theme-switching')
    stopSync = undefined
  }
  return stopSync
}

function setTheme(theme: Theme) {
  initializeTheme()
  preference = theme
  try { localStorage.setItem(THEME_PREFERENCE_KEY, theme) } catch { /* Keep in-memory choice when storage is unavailable. */ }
  clearTimeout(transitionTimer)
  if (!window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
    document.documentElement.classList.add('theme-switching')
    transitionTimer = setTimeout(() => document.documentElement.classList.remove('theme-switching'), 500)
  }
  applyTheme(theme === 'dark')
}

export function useTheme() {
  initializeTheme()
  return { isDark: readonly(isDark), setTheme, toggleTheme: () => setTheme(isDark.value ? 'light' : 'dark') }
}

if (import.meta.hot) import.meta.hot.dispose(() => stopSync?.())
