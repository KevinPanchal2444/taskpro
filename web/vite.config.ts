import tailwind from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { playwright } from '@vitest/browser-playwright'
import { defineConfig } from 'vitest/config'

// Tests of components run in the browser that is installed here, so nothing has to be downloaded: Edge on Windows, Chrome elsewhere.
const browser = playwright({ launchOptions: { channel: process.platform === 'win32' ? 'msedge' : 'chrome' } })
const inBrowser = '**/*.browser.test.tsx'

export default defineConfig({
  plugins: [react(), tailwind()],
  // Colours, typeface and symbols lie in design/, because the apps use them too.
  server: { port: 5173, strictPort: true, fs: { allow: ['..'] } },
  build: { manifest: true }, // `web build` of tools/dev weighs the scripts by it
  test: {
    projects: [
      // After the browser: the tests of the editor take every processor, and then the browser does not connect in time.
      { extends: true, test: { name: 'node', exclude: [inBrowser, 'node_modules'], sequence: { groupOrder: 1 } } },
      {
        extends: true,
        test: {
          name: 'browser',
          include: [inBrowser],
          browser: {
            enabled: true,
            headless: true,
            screenshotFailures: false,
            provider: browser,
            instances: [{ browser: 'chromium' }],
            connectTimeout: 180_000, // the other checks run at the same time
          },
        },
      },
    ],
  },
})
