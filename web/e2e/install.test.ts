import { afterAll, beforeAll, expect, test } from 'vitest'
import { browserName } from './browser'
import { start } from './server'

let server: Awaited<ReturnType<typeof start>>
beforeAll(async () => void (server = await start()), 300_000)
afterAll(() => server?.stop())

// Only Chrome says what is missing.
test.runIf(browserName === 'chromium')('the web app can be installed like a program', { timeout: 60_000 }, async () => {
  const context = await server.browser.newContext({ ignoreHTTPSErrors: true })
  const page = await context.newPage()
  await page.goto(server.address)
  const chrome = await context.newCDPSession(page)
  const { url, errors, data } = await chrome.send('Page.getAppManifest')
  expect([new URL(url).pathname, errors]).toEqual(['/app.webmanifest', []])
  await expect.poll(async () => (await chrome.send('Page.getInstallabilityErrors')).installabilityErrors.filter(e => e.errorId !== 'in-incognito'), { timeout: 5_000 }).toEqual([])
  // Every picture has the size that its place promises.
  const apple = await page.locator('link[rel=apple-touch-icon]').getAttribute('href')
  const { icons } = JSON.parse(data!) as { icons: { src: string; sizes: string }[] }
  for (const { src, sizes } of [...icons, { src: apple!, sizes: '180x180' }])
    expect(
      await page.evaluate(async src => {
        const picture = new Image()
        picture.src = src
        await picture.decode()
        return `${picture.naturalWidth}x${picture.naturalHeight}`
      }, src),
      src,
    ).toBe(sizes)
  await context.close()
})
