import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { chromium } from 'playwright'
import { build, preview } from 'vite'
import { expect, test, vi } from 'vitest'

test('the finished build shows a page at every address', { timeout: 120_000 }, async () => {
  const outDir = mkdtempSync(join(tmpdir(), 'taskpro-build-'))
  vi.stubEnv('NODE_ENV', 'production') // else the build would be one for development
  await build({ logLevel: 'error', build: { outDir } })
  const server = await preview({ logLevel: 'error', build: { outDir }, preview: { port: 0, host: '127.0.0.1' } })
  const browser = await chromium.launch({ channel: process.platform === 'win32' ? 'msedge' : 'chrome' })
  try {
    const page = await browser.newPage()
    const shown = async (path: string, text: string) => {
      await page.goto(server.resolvedUrls!.local[0] + path)
      await page.getByText(text).first().waitFor()
      expect(await page.locator('main').count()).toBe(1)
      return page.title()
    }
    expect(await shown('', 'The server is running.')).toBe('Taskpro - Taskpro')
    expect(await shown('nowhere', 'This page does not exist, or you may not see it')).toBe('This page does not exist, or you may not see it - Taskpro')
    await page.getByRole('link', { name: 'Go to the start' }).click()
    await page.getByText('The server is running.').waitFor()
    await shown('w/x', 'x')
  } finally {
    await browser.close()
    await server.close()
    rmSync(outDir, { recursive: true })
    vi.unstubAllEnvs()
  }
})
