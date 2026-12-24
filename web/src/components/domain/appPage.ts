/**
 * How an app's page is framed, wherever it is: its window, whichever bridge
 * it speaks, and its block inside a note (docs/plugins.md). Every app gets
 * the same: a plugin does not choose these.
 */
export const APP_SANDBOX = 'allow-scripts allow-same-origin allow-downloads allow-popups'
export const APP_ALLOW = 'fullscreen; clipboard-read; clipboard-write'

/** The page's address: who frames it, and the language it opens in. */
export function appSrc(url: string, lang: string, more: Record<string, string> = {}): string {
  return `${url}?${new URLSearchParams({ host: 'gosidian', origin: window.location.origin, lang, ...more })}`
}

const DARK = new Set(['catppuccin-mocha', 'tokyo-night', 'custom'])

/** The theme a page is told: it knows light and dark, not the presets. */
export const appTheme = (preset: string): 'light' | 'dark' => (DARK.has(preset) ? 'dark' : 'light')
