import { readFileSync } from 'node:fs'
import { parse } from '@formatjs/icu-messageformat-parser'
import tailwind from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { playwright } from '@vitest/browser-playwright'
import type { Plugin } from 'vite'
import { defineConfig } from 'vitest/config'
import { browserName, launchOptions } from './e2e/browser.ts'

const browser = playwright({ launchOptions })
const inBrowser = '**/*.browser.test.tsx'
const wholeServer = 'e2e/*.test.ts'

/** The typeface and the symbols lie in design/, so Vite does not know that their licences must go along. */
const designLicences: Plugin = {
  name: 'design-licences',
  apply: 'build',
  generateBundle() {
    for (const part of ['fonts', 'icons'])
      this.emitFile({ type: 'asset', fileName: `licences-${part}.txt`, source: readFileSync(new URL(`../design/${part}/LICENSE`, import.meta.url)) })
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
    handler(json) {
      const texts = Object.entries(JSON.parse(json) as Record<string, string>).map(([id, text]) => [id, parse(text)])
      return { code: `export default ${JSON.stringify(Object.fromEntries(texts))}`, moduleType: 'js' }
    },
  },
}

export default defineConfig({
  plugins: [react(), tailwind(), designLicences, parsedTexts],
  // Colours, typeface and symbols lie in design/, because the apps use them too.
  server: { port: 5173, strictPort: true, fs: { allow: ['..'] } },
  build: {
    manifest: true, // `web build` of tools/dev weighs the scripts by it
    license: { fileName: 'licences.md' },
  },
  test: {
    projects: [
      // After the browser: some of its tests watch the clock, and the tests of the editor take every processor.
      { extends: true, test: { name: 'node', exclude: [inBrowser, wholeServer, 'node_modules'], sequence: { groupOrder: 1 } } },
      // One after the other: each starts a container, and Chrome on Linux cuts all connections when Docker makes a network.
      { extends: true, test: { name: 'e2e', include: [wholeServer], fileParallelism: false, sequence: { groupOrder: 2 } } },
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
