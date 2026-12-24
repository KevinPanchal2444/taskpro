import type { Browser, Locator } from 'playwright'
import { expect } from 'vitest'

/** A browser of its own for one person, 320 px wide as when a page is enlarged four times. It is used with keys alone. */
export async function person(browser: Browser, address: string) {
  const page = await (await browser.newContext({ baseURL: address, viewport: { width: 320, height: 640 } })).newPage()
  const faults: string[] = []
  page.on('pageerror', e => faults.push(e.message))
  // The server refuses the style with which dialogs stop the page below from scrolling. Our page does not scroll as a whole,
  // so nothing is missing. This line can go when the server sends its random value for styles.
  const isKnown = (text: string) => text.startsWith("Applying inline style violates the following Content Security Policy directive 'style-src")
  page.on('console', m => m.text().includes('Content Security Policy') && !isKnown(m.text()) && faults.push(m.text()))

  /** Goes on with the tab key, in a menu with an arrow, until this has the focus, as somebody without a mouse has to. */
  async function to(target: Locator, key = 'Tab') {
    await target.waitFor()
    // After a timer, because menus move the focus with one, and the next key would go past the target.
    const hasFocus = () => target.evaluate(e => new Promise<boolean>(done => setTimeout(() => done(e === document.activeElement))))
    for (let i = 0; !(await hasFocus()); i++) {
      if (i === 60) {
        const at = await page.evaluate(() => document.activeElement?.outerHTML.slice(0, 300))
        throw new Error(`the key ${key} does not lead to ${target.toString()}, but to ${at}`)
      }
      await page.keyboard.press(key)
    }
    const isWhole = await target.evaluate(e => {
      const [own, around] = [e, e.closest('[role=dialog]') ?? document.documentElement].map(x => x.getBoundingClientRect()) as [DOMRect, DOMRect]
      return own.left >= around.left && own.right <= around.right && document.documentElement.scrollWidth <= innerWidth
    })
    expect(isWhole, `${target.toString()} is not cut off at the side`).toBe(true)
  }
  return {
    page,
    faults,
    to,
    press: (key: string) => page.keyboard.press(key),
    field: async (label: string, text: string) => {
      await to(page.getByLabel(label, { exact: true }))
      await page.keyboard.press('ControlOrMeta+a')
      await page.keyboard.type(text)
    },
    button: async (name: string) => {
      await to(page.getByRole('button', { name, exact: true }))
      await page.keyboard.press('Enter')
    },
    link: async (name: string) => {
      await to(page.getByRole('link', { name, exact: true }))
      await page.keyboard.press('Enter')
    },
    async sees(text: string | RegExp) {
      try {
        await page.getByText(text).first().waitFor()
      } catch {
        throw new Error(`${text} is not on the page ${page.url()}, but this:\n${await page.locator('body').innerText()}`)
      }
    },
  }
}
