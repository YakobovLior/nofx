export type ThemePreference = 'light' | 'dark' | 'system'

const storageKey = 'nofx-theme'

export function readThemePreference(): ThemePreference {
  try {
    const value = localStorage.getItem(storageKey)
    if (value === 'light' || value === 'dark' || value === 'system') return value
  } catch {
    // Storage may be unavailable in private browsing.
  }
  return 'system'
}

function applyTheme(preference: ThemePreference) {
  const dark = preference === 'dark' ||
    (preference === 'system' && window.matchMedia('(prefers-color-scheme: dark)').matches)
  document.documentElement.dataset.theme = dark ? 'dark' : 'light'
}

export function setThemePreference(preference: ThemePreference) {
  try {
    localStorage.setItem(storageKey, preference)
  } catch {
    // Apply the selection for this session even without storage.
  }
  applyTheme(preference)
}

export function initializeTheme() {
  applyTheme(readThemePreference())
  const media = window.matchMedia('(prefers-color-scheme: dark)')
  media.addEventListener('change', () => {
    if (readThemePreference() === 'system') applyTheme('system')
  })
  window.addEventListener('storage', (event) => {
    if (event.key === storageKey || event.key === null) applyTheme(readThemePreference())
  })
}
