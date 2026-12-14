import { describe, expect, it } from 'vitest'
import { readFileSync, readdirSync, statSync } from 'node:fs'
import { join } from 'node:path'

// The build puts a message with no parameter, link or plural in the web UI
// as its text (staticMessages in vite.config.ts), and <i18n-t> throws on a
// message that is a string: only in the build, where the runtime has no
// compiler, since the unit tests and the dev server keep the compiled tree.
// Every key an <i18n-t> names holds a parameter, the slot it fills, in every
// language that has it.

function files(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const p = join(dir, name)
    return statSync(p).isDirectory() ? files(p) : p.endsWith('.vue') ? [p] : []
  })
}

function message(catalog: unknown, key: string): unknown {
  let node = catalog
  for (const part of key.split('.')) {
    if (!node || typeof node !== 'object') return undefined
    node = (node as Record<string, unknown>)[part]
  }
  return node
}

// vitest runs from web/.
const CATALOGS = '../internal/i18n/catalogs'
const keys = [
  ...new Set(
    files('src').flatMap((f) =>
      [...readFileSync(f, 'utf8').matchAll(/<i18n-t\b[^>]*\bkeypath="([^"]+)"/g)].map((m) => m[1]!),
    ),
  ),
]
const languages = readdirSync(CATALOGS)
  .filter((f) => /^ui\.[a-z]+\.json$/.test(f))
  .map((f) => [f, JSON.parse(readFileSync(join(CATALOGS, f), 'utf8'))] as const)

describe('<i18n-t> keys', () => {
  it('are found in the sources', () => {
    expect(keys.length).toBeGreaterThan(0)
  })

  it.each(keys)('%s holds a parameter in every language', (key) => {
    for (const [file, catalog] of languages) {
      const m = message(catalog, key)
      if (m === undefined) continue // the language falls back to English
      expect(typeof m === 'string' && /\{\s*\w+\s*\}/.test(m), `${file}: ${String(m)}`).toBe(true)
    }
  })
})
