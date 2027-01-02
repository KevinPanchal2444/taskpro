import { readdirSync, readFileSync } from 'node:fs'
import { parse } from '@formatjs/icu-messageformat-parser'
import tailwind from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { playwright } from '@vitest/browser-playwright'
import type { Plugin } from 'vite'
import { defineConfig } from 'vitest/config'
import { browserName, launchOptions } from './e2e/browser.ts'
import { groupOf } from './src/i18n/groups.ts'

const browser = playwright({ launchOptions })
const inBrowser = '**/*.browser.test.tsx'
const wholeServer = 'e2e/*.test.ts'
const withClock = 'e2e/clock.test.ts'

/** The typeface and the symbols lie in design/, so Vite does not know that their licences must go along. */
const designLicences: Plugin = {
  name: 'design-licences',
  apply: 'build',
  generateBundle() {
    for (const part of ['fonts', 'icons'])
      this.emitFile({ type: 'asset', fileName: `licences-${part}.txt`, source: readFileSync(new URL(`../design/${part}/LICENSE`, import.meta.url)) })
  },
}

const icons = new URL('../design/icons/', import.meta.url)
const drawSymbols = () => {
  const all = readdirSync(icons).filter(file => file.endsWith('.svg'))
  const one = (file: string) => readFileSync(new URL(file, icons), 'utf8').replace(/^<svg [^>]*>/, `<symbol id="symbol-${file.slice(0, -4)}" viewBox="0 0 256 256">`).replace('</svg>', '</symbol>')
  return `<svg xmlns="http://www.w3.org/2000/svg">${all.map(one).join('')}</svg>`
}

/** All symbols in one picture. As a part of the program they would be a tenth of the first page. */
const symbols: Plugin = {
  name: 'symbols',
  configureServer: ({ middlewares }) =>
    void middlewares.use('/symbols.svg', (_, answer) => {
      answer.setHeader('Content-Type', 'image/svg+xml')
      answer.end(drawSymbols())
    }),
  generateBundle() {
    this.emitFile({ type: 'asset', fileName: 'symbols.svg', source: drawSymbols() })
  },
}

/**
 * The parser of the texts is as large as a page, so the built app gets the texts parsed and goes without it. A text with a
 * mistake stops the build. The library has an empty parser for this.
 */
const parsedTexts: Plugin = {
  name: 'parsed-texts',
  apply: 'build',
  enforce: 'pre',
  config: () => ({ resolve: { alias: { '@formatjs/icu-messageformat-parser': '@formatjs/icu-messageformat-parser/no-parser.js' } } }),
  transform: {
    filter: { id: /\/i18n\/en\.json$/ },
    handler: json => ({ code: textsOf(json, undefined), moduleType: 'js' }),
  },
}
const textsOf = (json: string, group: string | undefined) => {
  const texts = Object.entries(JSON.parse(json) as Record<string, string>).filter(([name]) => groupOf(name) === group)
  return `export default ${JSON.stringify(Object.fromEntries(texts.map(([name, text]) => [name, parse(text)])))}`
}

/** The texts that are not in the first page of the built app, see src/i18n/groups.ts. While developing none is missing there. */
let isBuild = false
const textGroups: Plugin = {
  name: 'text-groups',
  configResolved: ({ command }) => void (isBuild = command === 'build'),
  resolveId: id => (id.startsWith('texts:') ? `\0${id}` : undefined),
  load: id => {
    if (!id.startsWith('\0texts:')) return
    return isBuild ? textsOf(readFileSync(new URL('src/i18n/en.json', import.meta.url), 'utf8'), id.slice(7)) : 'export default {}'
  },
}

export default defineConfig({
  plugins: [react(), tailwind(), designLicences, symbols, parsedTexts, textGroups],
  // Colours, typeface and symbols lie in design/, because the apps use them too.
  server: { port: 5173, strictPort: true, fs: { allow: ['..'] }, proxy: { '/api': { target: 'http://127.0.0.1:8089', changeOrigin: false } } }, // the server of `dev up`, which wants its own name
  build: {
    manifest: true, // `web build` of tools/dev weighs the scripts by it
    license: { fileName: 'licences.md' },
  },
  test: {
    // Of itself it is one second, in which a busy machine does not load a page.
    expect: { poll: { timeout: 10_000 } },
    hookTimeout: 60_000, // WebKit sometimes takes 17 seconds to close
    projects: [
      // After the browser: some of its tests watch the clock, and the tests of the editor take every processor.
      { extends: true, test: { name: 'node', exclude: [inBrowser, wholeServer, 'node_modules'], sequence: { groupOrder: 1 } } },
      // Several beside each other, each with a server, a database and a browser of its own.
      { extends: true, test: { name: 'e2e', include: [wholeServer], exclude: [withClock], globalSetup: 'e2e/once.ts', maxWorkers: process.env.CI ? 2 : 4, sequence: { groupOrder: 2 } } },
      { extends: true, test: { name: 'e2e alone', include: [withClock], globalSetup: 'e2e/once.ts', sequence: { groupOrder: 3 } } },
      {
        extends: true,
        test: {
          name: 'browser',
          include: [inBrowser],
          browser: { enabled: true, headless: true, screenshotFailures: false, provider: browser, instances: [{ browser: browserName }] },
        },
      },
    ],
  },
})
