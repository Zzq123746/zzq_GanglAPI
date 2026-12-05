import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { computed } from 'vue'
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { dirname, resolve } from 'node:path'
import { runInNewContext } from 'node:vm'
import { initializeTheme, useTheme } from '../useTheme'

const preferenceKey = 'ganglapi.theme.preference'
const startupScript = readFileSync(resolve(dirname(fileURLToPath(import.meta.url)), '../../../public/theme-init.js'), 'utf8')
function runStartupScript() {
  runInNewContext(startupScript, { localStorage, document })
}

let systemTheme: MediaQueryList
beforeEach(() => {
  localStorage.clear()
  document.documentElement.className = ''
  systemTheme = Object.assign(new EventTarget(), { matches: false, media: '(prefers-color-scheme: dark)' }) as MediaQueryList
  vi.spyOn(window, 'matchMedia').mockImplementation(query => query.includes('color-scheme')
    ? systemTheme
    : Object.assign(new EventTarget(), { matches: true, media: query }) as MediaQueryList)
})
afterEach(() => {
  initializeTheme()()
  vi.restoreAllMocks()
  localStorage.clear()
  document.documentElement.className = ''
  delete document.documentElement.dataset.theme
})

describe('shared theme across routes', () => {
  it('starts dark for a new visitor even when the operating system is light', () => {
    expect(useTheme().isDark.value).toBe(true)
    expect(document.documentElement.dataset.theme).toBe('dark')
    expect(document.documentElement.style.colorScheme).toBe('dark')
  })
  it('honors an explicitly saved light theme even when the operating system is dark', () => {
    Object.assign(systemTheme, { matches: true })
    localStorage.setItem(preferenceKey, 'light')
    const theme = useTheme()
    expect(theme.isDark.value).toBe(false)
    expect(document.documentElement.classList.contains('dark')).toBe(false)
  })

  it('keeps a toggled theme for new page consumers and refreshes reactive chart colors', () => {
    localStorage.setItem(preferenceKey, 'light')
    const home = useTheme()
    const chartColor = computed(() => home.isDark.value ? 'white' : 'black')
    home.toggleTheme()
    const login = useTheme()
    expect(login.isDark.value).toBe(true)
    expect(chartColor.value).toBe('white')
    expect(localStorage.getItem(preferenceKey)).toBe('dark')
    login.toggleTheme()
    const dashboard = useTheme()
    expect(home.isDark.value).toBe(false)
    expect(dashboard.isDark.value).toBe(false)
    expect(chartColor.value).toBe('black')
    expect(document.documentElement.dataset.theme).toBe('light')
  })

  it.each(['dark', 'light'] as const)('restores the manual %s choice before and after the application starts again', (choice) => {
    useTheme().setTheme(choice)
    initializeTheme()()
    document.documentElement.classList.toggle('dark', choice !== 'dark')
    runStartupScript()
    expect(document.documentElement.dataset.theme).toBe(choice)
    initializeTheme()
    expect(document.documentElement.classList.contains('dark')).toBe(choice === 'dark')
    expect(useTheme().isDark.value).toBe(choice === 'dark')
  })

  it('keeps the dark default and manual choice independent of system changes', () => {
    const theme = useTheme()
    Object.assign(systemTheme, { matches: true })
    systemTheme.dispatchEvent(new Event('change'))
    expect(theme.isDark.value).toBe(true)
    Object.assign(systemTheme, { matches: false })
    systemTheme.dispatchEvent(new Event('change'))
    expect(theme.isDark.value).toBe(true)
    theme.setTheme('light')
    systemTheme.dispatchEvent(new Event('change'))
    expect(theme.isDark.value).toBe(false)
  })

  it('syncs other tabs and returns to dark when the preference is removed', () => {
    const theme = useTheme()
    localStorage.setItem(preferenceKey, 'light')
    window.dispatchEvent(new StorageEvent('storage', { key: preferenceKey, newValue: 'light' }))
    expect(theme.isDark.value).toBe(false)
    localStorage.removeItem(preferenceKey)
    window.dispatchEvent(new StorageEvent('storage', { key: preferenceKey, newValue: null }))
    expect(theme.isDark.value).toBe(true)
  })

  it('keeps an in-memory choice across pages when browser storage is unavailable', () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => { throw new Error('blocked') })
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('blocked') })
    runStartupScript()
    expect(useTheme().isDark.value).toBe(true)
    useTheme().setTheme('light')
    expect(useTheme().isDark.value).toBe(false)
    expect(document.documentElement.classList.contains('dark')).toBe(false)
  })

  it.each([null, 'system', 'auto', 'invalid'])('defaults to dark in both startup paths for preference %s despite a legacy light value', value => {
    localStorage.setItem('theme', 'light')
    if (value !== null) localStorage.setItem(preferenceKey, value)
    runStartupScript()
    expect(document.documentElement.dataset.theme).toBe('dark')
    expect(useTheme().isDark.value).toBe(true)
    // Initialization never claims an automatic default was a manual selection.
    expect(localStorage.getItem(preferenceKey)).toBe(value)
    window.dispatchEvent(new StorageEvent('storage', { key: 'theme', newValue: 'light' }))
    expect(useTheme().isDark.value).toBe(true)
  })

  it('returns to dark across tabs after site storage is cleared', () => {
    const theme = useTheme()
    theme.setTheme('light')
    localStorage.clear()
    window.dispatchEvent(new StorageEvent('storage', { key: null }))
    expect(theme.isDark.value).toBe(true)
    expect(document.documentElement.style.colorScheme).toBe('dark')
  })
})
