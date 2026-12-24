import { readFileSync } from 'node:fs'
import tailwind from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { playwright } from '@vitest/browser-playwright'
import type { Plugin } from 'vite'
import { defineConfig } from 'vitest/config'

// Tests of components run in the browser that is installed here, so nothing has to be downloaded: Edge on Windows, Chrome elsewhere.
const browser = playwright({ launchOptions: { channel: process.platform === 'win32' ? 'msedge' : 'chrome' } })
const inBrowser = '**/*.browser.test.tsx'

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
      { extends: true, test: { name: 'node', exclude: [inBrowser, 'node_modules'], sequence: { groupOrder: 1 } } },
      {
        extends: true,
        test: {
          name: 'browser',
          include: [inBrowser],
          browser: { enabled: true, headless: true, screenshotFailures: false, provider: browser, instances: [{ browser: 'chromium' }] },
        },
      },
    ],
  },
})
