import { readFileSync } from 'node:fs'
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

export default defineConfig({
  plugins: [react(), tailwind(), designLicences],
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
