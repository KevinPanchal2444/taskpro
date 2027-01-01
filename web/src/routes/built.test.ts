import { mkdtempSync, readFileSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { chromium } from 'playwright'
import { build, preview } from 'vite'
import { expect, test, vi } from 'vitest'

const me = { id: 'a', name: 'Ann Lee', email: 'ann@example.com', timezone: 'UTC', locale: 'en', has_password: true, workspaces: [] }

test('the finished build shows a page at every address, and a part of it that does not arrive takes nothing away', { timeout: 120_000 }, async () => {
  const outDir = mkdtempSync(join(tmpdir(), 'taskpro-build-'))
  vi.stubEnv('NODE_ENV', 'production') // else the build would be one for development
  await build({ logLevel: 'error', build: { outDir } })
  const server = await preview({ logLevel: 'error', build: { outDir }, preview: { port: 0, host: '127.0.0.1' } })
  const browser = await chromium.launch({ channel: process.platform === 'win32' ? 'msedge' : 'chrome' })
  try {
    // Whoever delivers a package has to deliver its licence.
    expect(readFileSync(join(outDir, 'licences.md'), 'utf8')).toContain('react-dom')
    for (const part of ['fonts', 'icons']) expect(readFileSync(join(outDir, `licences-${part}.txt`), 'utf8')).toContain('Copyright')

    const page = await browser.newPage()
    await page.route('**/api/v1/**', route => {
      const known = route.request().url().endsWith('/me')
      return route.fulfill({ status: known ? 200 : 404, json: known ? me : { code: 'not_found' }, headers: { 'Taskpro-Request-Id': 'r1' } })
    })
    const shown = async (path: string, text: string) => {
      await page.goto(server.resolvedUrls!.local[0] + path)
      await page.getByText(text).first().waitFor()
      expect(await page.locator('main').count()).toBe(1)
      return page.title()
    }
    expect(await shown('', 'You do not belong to a workspace')).toBe('Your workspaces - Taskpro')
    expect(await shown('nowhere', 'This page does not exist, or you may not see it')).toBe('This page does not exist, or you may not see it - Taskpro')
    await page.getByRole('link', { name: 'Go to the start' }).click()
    await page.getByText('You do not belong to a workspace').waitFor()
    await shown('w/x', 'This page does not exist, or you may not see it')

    await shown('account/profile', 'You sign in with')
    await page.evaluate(() => Object.assign(window, { isSamePage: true }))
    await page.route('**/assets/Security-*.js', route => route.abort())
    await page.getByRole('link', { name: 'Security' }).click()
    await page.getByText('The program for this page did not arrive').waitFor()
    await page.unroute('**/assets/Security-*.js')
    await page.getByRole('button', { name: 'Try again' }).click()
    await page.getByLabel('New password').waitFor()
    expect(await page.evaluate(() => 'isSamePage' in window)).toBe(true)
  } finally {
    await browser.close()
    await server.close()
    rmSync(outDir, { recursive: true })
    vi.unstubAllEnvs()
  }
})
