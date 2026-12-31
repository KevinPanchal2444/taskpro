import axe from 'axe-core'
import type { Page } from 'playwright'
import { expect } from 'vitest'
import { browserName } from './browser'
import { person } from './keyboard'
import { start } from './server'

export const password = 'seven quiet harbours'
// The longest that the server takes, with a word that fits on no line of a phone.
export const longWord = 'Wasserwirtschaftsverwaltungsgemeinschaftsbetriebsgesellschaft'
export const longPerson = `Maximiliana-Alexandrina von ${longWord} zu Norden`
export const longPlace = `${longWord} Norddeutschland AG`
export const longAddress = (who: string) => `${who}.with.a.rather.long.address@department.of.water.example.com`

export const count = (change: string) => `with changed as (${change} returning 1) select count(*)::text from changed`

export const patient = { timeout: 5_000 }
export const button = (page: Page, name: string | RegExp) => page.getByRole('button', { name, exact: true })
/** What has the focus: its element and its text or label. */
export const focus = (page: Page) =>
  expect.poll(() => page.evaluate(() => `${document.activeElement?.tagName} ${document.activeElement?.ariaLabel ?? document.activeElement?.textContent}`), patient)

/** The cursor comes into the first field a moment after a form is drawn, and would leave the field in which a test already types. */
export const cursorIn = (page: Page, label: string) => page.getByLabel(label).and(page.locator(':focus')).waitFor()

/** Comes back to the tab, which asks everything again that is older than a second, until the page shows this. */
export const comeBack = (page: Page, see: () => Promise<unknown>) =>
  expect.poll(async () => {
    await page.evaluate(() => void dispatchEvent(new Event('visibilitychange')))
    return see()
  }, patient)

/** A server for tests that look at pages, and what they do on it. */
export async function looking() {
  const server = await start()
  /** Somebody with the password of Ann, and with this role in the workspaces. */
  async function join(name: string, email: string, places: Record<string, string> = {}) {
    await server.ask(count(`insert into auth.users (name, email, password_hash) select '${name}', '${email}', password_hash from auth.users where is_instance_admin`))
    for (const [slug, role] of Object.entries(places))
      await server.ask(
        count(`insert into workspace_members (workspace_id, user_id, role) select w.id, u.id, '${role}' from workspaces w, auth.users u where w.slug = '${slug}' and u.email = '${email}'`),
      )
  }

  async function open() {
    const { page, faults } = await person(server.browser, server.address)
    page.setDefaultTimeout(10_000)
    await page.emulateMedia({ reducedMotion: 'reduce' })
    await page.context().addInitScript({ content: axe.source })
    return { page, faults }
  }
  async function signIn(email: string, to: string) {
    const { page, faults } = await open()
    await page.goto(`/sign-in?to=${to}`)
    await page.getByLabel('Mail address').fill(email)
    await page.getByLabel('Password', { exact: true }).fill(password)
    await page.keyboard.press('Enter')
    await page.waitForURL(url => url.pathname === to)
    await page.locator('main h1').waitFor()
    return { page, faults }
  }

  /** The set-up of the server by somebody with a long name, with the workspace blue-door. */
  async function setUp(page: Page) {
    await page.goto(`/setup#${server.setup}`)
    await page.getByLabel('Your name').fill(longPerson)
    await page.getByLabel('Mail address').fill('ann@example.com')
    await page.getByLabel('Password', { exact: true }).fill(password)
    await button(page, 'Next').click()
    await cursorIn(page, 'Name of the workspace')
    await page.getByLabel('Name of the workspace').fill(longPlace)
    await page.getByLabel('Part of the address').fill('blue-door')
    await button(page, 'Set up Taskpro').click()
    await page.waitForURL('**/w/blue-door')
  }

  const seen: string[] = []
  const wrong: string[] = []

  /** Until everything has moved, and the colours have changed. */
  const settle = (page: Page) =>
    page.evaluate(async () => {
      // Several times, because in WebKit what is inside changes its colour only after what is around it.
      for (let quiet = 0; quiet < 4; quiet++) {
        await new Promise(done => requestAnimationFrame(() => setTimeout(done, 15)))
        for (const a of document.getAnimations())
          if (a.effect?.getComputedTiming().iterations !== Infinity) {
            a.finish()
            quiet = 0
          }
      }
    })

  /** What reaches over the side of the page or of its own box. */
  const tooWide = (page: Page) =>
    page.evaluate(() => {
      const rows = '[role=group].overflow-x-auto, [data-text] pre, [data-text] [data-table]' // what scrolls by itself
      const all = [...document.querySelectorAll<HTMLElement>('body *')].filter(e => e.checkVisibility() && !e.closest('.sr-only, [href="#main"], nav > :first-child, svg'))
      const isWrong = (e: HTMLElement) => {
        const own = e.getBoundingClientRect()
        const around = (e.parentElement!.closest('[role=dialog]') ?? document.documentElement).getBoundingClientRect()
        const isCut = own.width > 0 && (own.left < around.left - 1 || own.right > around.right + 1)
        const { overflowX, display } = getComputedStyle(e)
        // Names in a list are shortened on purpose, with the whole one in the title. The choices of a form stand out by 8 px.
        const isFree = display === 'inline' || overflowX === 'hidden' || e.matches(rows) || e.matches('[data-board]') || e.matches('input, textarea, :has(> fieldset)')
        // What stands in a shortened name is cut with it.
        return (isCut && !e.closest(rows) && !e.closest('.truncate > *')) || (!isFree && e.scrollWidth > e.clientWidth + 1)
      }
      // Twice, because WebKit gives an old width for a card that was out of sight until now.
      return all
        .filter(isWrong)
        .filter(isWrong)
        .map(e => {
          const right = e.getBoundingClientRect().right
          const inside = [...e.querySelectorAll('*')].filter(i => i.getBoundingClientRect().right > right + 1).slice(0, 3)
          return `${e.scrollWidth} in ${e.clientWidth} px, ${e.outerHTML.slice(0, 100)}, because of ${inside.map(i => i.outerHTML.slice(0, 100)).join(' | ')}`
        })
    })

  /** Text that is cut off below, and what has the focus but lies under something else. */
  const hidden = (page: Page) =>
    page.evaluate(async () => {
      const found: string[] = []
      const say = (what: string, e: Element) => found.push(`${what}: ${e.outerHTML.slice(0, 160)}`)
      const around = document.querySelector('[role=dialog]') ?? document.body
      for (const e of around.querySelectorAll<HTMLElement>('*')) {
        if (!e.checkVisibility() || e.closest('.sr-only, svg, [inert]') || !['hidden', 'clip'].includes(getComputedStyle(e).overflowY)) continue
        // Letters may stand out of a line by a part of their height without being cut. What is 1 px high is only for screen readers.
        if (e.clientHeight > 1 && e.innerText?.trim() && e.scrollHeight > e.clientHeight * 1.15 + 1 && getComputedStyle(e).webkitLineClamp === 'none') say(`${e.scrollHeight} in ${e.clientHeight} px high`, e)
      }
      const before = document.activeElement as HTMLElement | null
      if (document.querySelector('[role=menu], [role=listbox]')) return found // it closes when the focus leaves it
      const all = [...around.querySelectorAll<HTMLElement>('a[href], button, input, select, textarea, [tabindex], [contenteditable=true]')]
      before?.blur() // the browser scrolls only when the focus moves
      for (const e of all.filter(e => e.tabIndex >= 0 && !e.matches(':disabled') && !e.closest('[inert]') && e.checkVisibility({ visibilityProperty: true })).slice(0, 80)) {
        e.focus()
        if (document.activeElement !== e) continue
        // A second time a moment later, because a page may still be scrolling.
        for (let look = 0; look < 2; look++) {
          const own = e.closest('label') ?? e
          const { left, top: above, width, bottom } = own.getBoundingClientRect()
          const top = Math.max(0, above) // a text can be longer than the window
          const height = Math.min(innerHeight, bottom) - top
          const isSeen = [0.1, 0.3, 0.5, 0.7, 0.9].some(x =>
            [0.1, 0.5, 0.9].some(y => {
              const at = document.elementFromPoint(left + width * x, top + height * y)
              return !!at && (own.contains(at) || at.contains(own) || !!at.closest('[data-messages]')) // a message goes away by itself, or can be closed
            }),
          )
          if (!width || isSeen) break
          if (look) say('the focus is hidden', e)
          await new Promise(done => setTimeout(done, 150))
        }
      }
      before?.focus()
      return found
    })

  /** What looks like a title and is none for a screen reader, which goes from title to title. */
  const looksLikeTitle = (page: Page) =>
    page.evaluate(() =>
      [...document.querySelectorAll<HTMLElement>('main *')]
        .filter(e => e.checkVisibility() && [...e.childNodes].some(n => n.nodeType === Node.TEXT_NODE && n.textContent!.trim()) && Number(getComputedStyle(e).fontWeight) >= 600)
        .filter(e => !e.closest('h1, h2, h3, h4, h5, h6, a, button, label, legend, th, dt, strong, summary, [data-text], [contenteditable], [aria-hidden=true], [role=columnheader], [role=status], p:has(img), .sr-only'))
        .map(e => `looks like a title: ${e.outerHTML.slice(0, 160)}`),
    )

  /** A field with a fault below it that a screen reader is not told to be wrong. */
  const notToldAsWrong = (page: Page) =>
    page.evaluate(() =>
      [...document.querySelectorAll<HTMLElement>('input, select, textarea')]
        .filter(e => (e.getAttribute('aria-describedby') ?? '').split(' ').some(id => document.getElementById(id)?.querySelector('.text-danger')))
        .filter(e => !e.closest('[aria-invalid=true]') && e.getAttribute('type') !== 'radio')
        .map(e => `not told as wrong: ${e.outerHTML.slice(0, 160)}`),
    )

  /** 400% on a screen of 1280 × 1024, letters of twice the size in the settings of the browser, and the distances of WCAG 1.4.12. */
  const larger = [
    ['400%', 320, 256, ''],
    ['text of 200%', 1280, 720, ''],
    ['wide text', 320, 720, 'body * { line-height: 1.5 !important; letter-spacing: 0.12em !important; word-spacing: 0.16em !important } p { margin-block-end: 2em !important }'],
  ] as const

  /** Looks at what is on the page now. Everything that is wrong is told at the end, not only the first. */
  async function look(page: Page, name: string, widths = [320, 1280]) {
    seen.push(name)
    for (const width of widths) {
      await page.setViewportSize({ width, height: 720 })
      await settle(page)
      const mark = await page.evaluate(() => {
        const nav = document.querySelector('body nav')
        const [field, here] = [nav?.querySelector(':scope > [class*=spine-here]'), nav?.querySelector('[aria-current]')].map(e => e?.getBoundingClientRect())
        return field?.height && here && innerWidth > 767 ? Math.abs(field.top - here.top) : 0
      })
      if (mark > 1) wrong.push(`${name}, ${width} px: the mark is ${mark} px away from the present entry`)
      // For whoever wants to see the pages too: a folder.
      if (process.env.TASKPRO_PICTURES) await page.screenshot({ path: `${process.env.TASKPRO_PICTURES}/${name.replaceAll(' ', '-')}-${width}.png` })
      const sideways = await tooWide(page)
      wrong.push(...sideways.map(e => `${name}, ${width} px, sideways: ${e}`))
      for (const colorScheme of ['light', 'dark'] as const) {
        await page.emulateMedia({ colorScheme })
        // WebKit takes the new colours a moment later.
        const hasInk = () => {
          const { color } = getComputedStyle(document.body)
          const ink = getComputedStyle(document.body).getPropertyValue('--ink')
          return color.includes([1, 3, 5].map(at => parseInt(ink.slice(at, at + 2), 16)).join(', '))
        }
        await expect.poll(() => page.evaluate(hasInk), patient).toBe(true)
        await settle(page)
        const found = await page.evaluate(async () => {
          const { violations } = await (window as unknown as { axe: typeof axe }).axe.run(document)
          return violations.map(v => `${v.id}: ${v.nodes.map(n => n.html.slice(0, 160)).join(' | ')}`)
        })
        wrong.push(...found.map(f => `${name}, ${width} px, ${colorScheme}: ${f}`))
      }
    }
    wrong.push(...[...(await looksLikeTitle(page)), ...(await notToldAsWrong(page))].map(e => `${name}: ${e}`))
    await page.emulateMedia({ colorScheme: 'light' })
    const size = page.viewportSize()!
    const chrome = browserName === 'chromium' ? await page.context().newCDPSession(page) : undefined // only there a test can set the letters
    for (const [how, width, height, css] of larger) {
      if (how === 'text of 200%' && !chrome) continue
      await chrome?.send('Page.setFontSizes', { fontSizes: { standard: how === 'text of 200%' ? 32 : 16 } })
      await page.setViewportSize({ width, height })
      await page.evaluate(css => {
        const sheet = new CSSStyleSheet()
        sheet.replaceSync(css)
        document.adoptedStyleSheets = [sheet]
      }, css)
      await settle(page)
      wrong.push(...[...(await tooWide(page)), ...(await hidden(page))].map(e => `${name}, ${how}: ${e}`))
      if (process.env.TASKPRO_PICTURES) await page.screenshot({ path: `${process.env.TASKPRO_PICTURES}/${name.replaceAll(' ', '-')}-${how.replaceAll(/\W/g, '')}.png` })
    }
    await chrome?.detach()
    await page.evaluate(() => void (document.adoptedStyleSheets = []))
    await page.setViewportSize(size)
    await settle(page) // or the next press comes while the page is still moving
  }

  async function lookAt(page: Page, path: string, name = path) {
    await page.goto(path)
    await page.locator('main h1').waitFor()
    await expect.poll(() => page.locator('[data-loading]').count(), patient).toBe(0)
    await look(page, name)
  }

  /** Every page and its dialogs, light and dark, 320 and 1280 px wide, with the longest names. */
  const nothingWrong = (atLeast: number) => {
    expect(wrong).toEqual([])
    expect(seen.length).toBeGreaterThan(atLeast)
  }
  return { ...server, join, open, signIn, setUp, look, lookAt, nothingWrong }
}
export type Looking = Awaited<ReturnType<typeof looking>>
