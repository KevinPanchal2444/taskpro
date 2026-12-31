import type { Browser, Locator } from 'playwright'
import { expect } from 'vitest'
import { browserName } from './browser'

/** A browser of its own for one person, 320 px wide as when a page is enlarged four times. It is used with keys alone. */
export async function person(browser: Browser, address: string) {
  const context = await browser.newContext({ baseURL: address, ignoreHTTPSErrors: true, viewport: { width: 320, height: 640 } })
  // WebKit sometimes does not go on with a page that the server has answered, cause unknown. Then it gets a second try.
  if (browserName === 'webkit')
    context.on('page', page => {
      const goto = page.goto.bind(page)
      page.goto = (url, options) => goto(url, { timeout: 10_000, ...options }).catch(() => goto(url, options))
    })
  const page = await context.newPage()
  const faults: string[] = []
  page.on('pageerror', e => faults.push(e.message))
  page.on('console', m => m.text().includes('Content Security Policy') && faults.push(m.text()))

  async function orSay(what: string, waiting: Promise<unknown>) {
    try {
      await waiting
    } catch {
      throw new Error(`${what} is not on the page ${page.url()}, but this:\n${await page.locator('body').innerText()}\n${faults.join('\n')}`)
    }
  }
  const isThere = (what: Locator) => orSay(what.toString(), what.waitFor())

  /** A ring, and not only another shade behind it, which hardly differs and is not there in the high contrast of Windows. */
  const showsFocus = async (what: Locator) => {
    const isSeen = await what.evaluate(e => (getComputedStyle(e).outlineStyle !== 'none' && parseFloat(getComputedStyle(e).outlineWidth) >= 2) || e.matches('input, textarea, [contenteditable=true]'))
    expect(isSeen, `one sees that ${what.toString()} has the focus`).toBe(true)
  }

  /** Goes on with the tab key, in a menu with an arrow, until this has the focus, as somebody without a mouse has to. */
  async function to(target: Locator, key = 'Tab') {
    await isThere(target)
    // After a timer, because menus move the focus with one, and the next key would go past the target.
    const hasFocus = () => target.evaluate(e => new Promise<boolean>(done => setTimeout(() => done(e === document.activeElement))))
    // After the last element the focus goes to the address bar, and from there to the first one. Firefox has no address bar
    // here, and would go on at the last selected text.
    const goRound = () => page.evaluate(() => void (document.activeElement === document.body && getSelection()?.removeAllRanges()))
    const way: (string | undefined)[] = []
    while (!(await hasFocus())) {
      way.push(await page.evaluate(() => document.activeElement?.outerHTML.replace(/ class="[^"]*"/g, '').slice(0, 80)))
      if (way.length === 60) throw new Error(`the key ${key} does not lead to ${target.toString()}, but to\n${way.slice(-15).join('\n')}`)
      await goRound()
      await page.keyboard.press(key)
    }
    const isWhole = () => target.evaluate(e => {
      const [own, around] = [e, e.closest('[role=dialog]') ?? document.documentElement].map(x => x.getBoundingClientRect()) as [DOMRect, DOMRect]
      return own.left >= around.left && own.right <= around.right && document.documentElement.scrollWidth <= innerWidth
    })
    // Again for a second, because a panel may still be coming in from the side.
    for (let left = 20; left && !(await isWhole()); left--) await page.waitForTimeout(50)
    expect(await isWhole(), `${target.toString()} is not cut off at the side`).toBe(true)
    if (way.length) await showsFocus(target) // Firefox draws no ring where a script has set the focus after a press of the mouse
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
      await to(page.getByRole('button', { name, exact: true }).and(page.locator(':not([inert] *)'))) // not in a message that is going away
      await page.keyboard.press('Enter')
    },
    /** The button of the open dialog. The page often has one of the same name, which opened it. */
    confirm: async (name: string) => {
      await to(page.getByRole('dialog').getByRole('button', { name, exact: true }))
      await page.keyboard.press('Enter')
    },
    /** Chooses in the open menu by typing. The mark comes a moment after the letters if the computer is busy. */
    choose: async (typed: string) => {
      const menu = page.getByRole('menu')
      await isThere(menu.getByText(new RegExp(`^${typed}`)).first())
      await page.keyboard.type(typed, { delay: 20 })
      await isThere(menu.locator('[data-highlighted]').filter({ hasText: typed }))
      await showsFocus(menu.locator('[data-highlighted]').filter({ hasText: typed }))
      await page.keyboard.press('Enter')
      await expect.poll(() => menu.count()).toBe(0)
    },
    link: async (name: string) => {
      await to(page.getByRole('link', { name, exact: true }))
      await page.keyboard.press('Enter')
    },
    arrives: (address: string) => orSay(address, page.waitForURL(address)),
    sees: (text: string | RegExp) => isThere(page.getByText(text).first()),
  }
}
