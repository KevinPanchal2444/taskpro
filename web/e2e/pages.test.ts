import axe from 'axe-core'
import { afterAll, beforeAll, describe, expect, test } from 'vitest'
import { person } from './keyboard'
import { start } from './server'

let server: Awaited<ReturnType<typeof start>>
beforeAll(async () => void (server = await start()), 300_000)
afterAll(() => server?.stop())

const password = 'seven quiet harbours'
// The longest that the server takes, with a word that fits on no line of a phone.
const longWord = 'Wasserwirtschaftsverwaltungsgemeinschaftsbetriebsgesellschaft'
const longPerson = `Maximiliana-Alexandrina von ${longWord} zu Norden`
const longPlace = `${longWord} Norddeutschland AG`
const longAddress = (who: string) => `${who}.with.a.rather.long.address@department.of.water.example.com`

const count = (change: string) => `with changed as (${change} returning 1) select count(*)::text from changed`
/** Somebody with the password of Ann, and with this role in the workspaces. */
async function join(name: string, email: string, places: Record<string, string> = {}) {
  await server.ask(count(`insert into auth.users (name, email, password_hash) select '${name}', '${email}', password_hash from auth.users where is_instance_admin`))
  for (const [slug, role] of Object.entries(places))
    await server.ask(
      count(`insert into workspace_members (workspace_id, user_id, role) select w.id, u.id, '${role}' from workspaces w, auth.users u where w.slug = '${slug}' and u.email = '${email}'`),
    )
}

type Person = Awaited<ReturnType<typeof person>>
type Page = Person['page']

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
const patient = { timeout: 5_000 }
const button = (page: Page, name: string | RegExp) => page.getByRole('button', { name, exact: true })
/** What has the focus: its element and its text or label. */
const focus = (page: Page) =>
  expect.poll(() => page.evaluate(() => `${document.activeElement?.tagName} ${document.activeElement?.ariaLabel ?? document.activeElement?.textContent}`), patient)

/** Comes back to the tab, which asks everything again that is older than a second, until the page shows this. */
const comeBack = (page: Page, see: () => Promise<unknown>) =>
  expect.poll(async () => {
    await page.evaluate(() => void dispatchEvent(new Event('visibilitychange')))
    return see()
  }, patient)

describe('every page and its dialogs, light and dark, 320 and 1280 px wide, with the longest names', () => {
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

  /** Looks at what is on the page now. Everything that is wrong is told at the end, not only the first. */
  async function look(page: Page, name: string, widths = [320, 1280]) {
    seen.push(name)
    for (const width of widths) {
      await page.setViewportSize({ width, height: 720 })
      await settle(page)
      const sideways = await page.evaluate(() => {
        const rows = '[role=group].overflow-x-auto' // buttons in one line that scrolls
        const all = [...document.querySelectorAll<HTMLElement>('body *')].filter(e => e.checkVisibility() && !e.closest('.sr-only, [href="#main"], nav > :first-child, svg'))
        return all
          .filter(e => {
            const own = e.getBoundingClientRect()
            const around = (e.parentElement!.closest('[role=dialog]') ?? document.documentElement).getBoundingClientRect()
            const isCut = own.width > 0 && (own.left < around.left - 1 || own.right > around.right + 1)
            const { overflowX, display } = getComputedStyle(e)
            // Names in a list are shortened on purpose, with the whole one in the title. The choices of a form stand out by 8 px.
            const isFree = display === 'inline' || overflowX === 'hidden' || e.matches(rows) || e.matches('input, textarea, :has(> fieldset)')
            return (isCut && !e.closest(rows)) || (!isFree && e.scrollWidth > e.clientWidth + 1)
          })
          .map(e => e.outerHTML.slice(0, 160))
      })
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
    await page.emulateMedia({ colorScheme: 'light' })
  }

  async function lookAt(page: Page, path: string, name = path) {
    await page.goto(path)
    await page.locator('main h1').waitFor()
    await expect.poll(() => page.locator('[data-loading]').count(), patient).toBe(0)
    await look(page, name)
  }

  test('before signing in, and with every mailed link', { timeout: 120_000 }, async () => {
    const { page } = await open()
    await lookAt(page, '/setup', 'set-up without its link')
    await page.goto('about:blank')
    await lookAt(page, `/setup#${server.setup}`, 'set-up, first step')
    await button(page, 'Next').click()
    await look(page, 'set-up, first step with faults')
    await page.getByLabel('Your name').fill(longPerson)
    await page.getByLabel('Mail address').fill('ann@example.com')
    await page.getByLabel('Password', { exact: true }).fill(password)
    await button(page, 'Next').click()
    await page.getByLabel('Name of the workspace').fill(longPlace)
    await page.getByLabel('Part of the address').fill('blue-door')
    await look(page, 'set-up, second step')
    await button(page, 'Set up Taskpro').click()
    await page.waitForURL('**/w/blue-door')

    // What Ann sends: invitations to somebody new, to somebody with an account, and to an address that is not proved.
    await join('Gus Roy', longAddress('gus'))
    await page.goto('/w/blue-door/settings/people')
    await button(page, 'Invite people').click()
    await page.getByLabel('Mail addresses').fill(`${longAddress('gus')}, ${longAddress('fay')}`)
    await button(page, 'Send invitation').click()
    const links: Record<string, string> = {}
    for (const { text, path } of [await server.mail(), await server.mail()]) links[text.includes('gus.with') ? 'gus' : 'fay'] = path

    await lookAt(page, links.gus!, 'invitation for somebody else')
    await button(page, `Use ${longAddress('gus')}`).click()
    await focus(page).toBe('H1 Your invitation')
    await look(page, 'invitation, with a password')
    const { page: fresh } = await open()
    await lookAt(fresh, links.fay!, 'invitation, new account')
    await lookAt(fresh, '/invite', 'invitation without its link')
    await fresh.goto('about:blank')
    await lookAt(fresh, '/invite#wrong', 'invitation that has ended')
    const gus = await signIn(longAddress('gus'), '/account/profile')
    await gus.page.goto(links.gus!)
    await button(gus.page, `Join ${longPlace}`).waitFor()
    await look(gus.page, 'invitation, signed in')

    // This server sends mails, so what others show for a copied link is put in here.
    const answers = { 'Taskpro-Request-Id': 'r1' }
    const copied = { workspace: longPlace, invited_by: longPerson, role: 'admin', email: longAddress('eve'), signed_in_as: null, account_exists: false, confirm: true }
    await fresh.route('**/invitations/show', route => route.fulfill({ headers: answers, json: copied }))
    await fresh.route('**/invitations/accept', route => route.fulfill({ headers: answers, json: { joined: false, slug: '' } }))
    await fresh.goto('about:blank')
    await fresh.goto('/invite#copied')
    await button(fresh, 'Send the mail').waitFor()
    await look(fresh, 'invitation by a copied link')
    const mailed = await fresh.locator('main [role=status]').elementHandle()
    await button(fresh, 'Send the mail').click()
    await expect.poll(() => mailed!.textContent(), patient).toContain('A mail is on its way')
    await focus(fresh).toBe('H1 Your invitation')
    await look(fresh, 'invitation, mail sent')

    await lookAt(fresh, '/sign-in')
    await button(fresh, 'Sign in').click()
    await look(fresh, 'signing in with faults')
    await lookAt(fresh, '/forgot-password')
    await fresh.getByLabel('Mail address').fill(longAddress('gus'))
    const said = await fresh.locator('main [role=status]').elementHandle()
    await button(fresh, 'Send the link').click()
    await expect.poll(() => said!.textContent(), patient).toContain('If gus.with')
    await focus(fresh).toBe('H1 Forgot your password?')
    await look(fresh, 'forgotten password, sent')
    await lookAt(fresh, '/reset', 'new password without a link')
    await fresh.goto('about:blank')
    await lookAt(fresh, (await server.mail()).path, 'new password')
    // A screen reader reads out only what changes in an area that was there before, so it must be the same one.
    const result = await fresh.locator('main [role=status]').elementHandle()
    await fresh.getByLabel('New password').fill(password.replace('seven', 'eight'))
    await button(fresh, 'Set password').click()
    await expect.poll(() => result!.textContent(), patient).toContain('Your new password works.')
    await focus(fresh).toBe('H1 Set a new password')
    await look(fresh, 'new password, done')
    await server.ask(count(`update auth.users set password_hash = (select password_hash from auth.users where is_instance_admin) where name = 'Gus Roy'`))

    await page.goto('/account/profile')
    await page.getByLabel('New address').fill(longAddress('ann'))
    await button(page, 'Change address').click()
    await page.getByText('A mail is on its way').waitFor()
    await look(page, 'profile, new address sent')
    const mails = [await server.mail(), await server.mail()]
    const [confirm, stop] = ['/confirm-email', '/stop-email-change'].map(path => mails.find(m => m.path.startsWith(path))!.path)
    await fresh.goto('about:blank')
    await lookAt(fresh, confirm!, 'new address')
    await fresh.goto('about:blank')
    await lookAt(fresh, stop!, 'stopping a new address')
    const stopped = await fresh.locator('main [role=status]').elementHandle()
    await button(fresh, 'Stop the change').click()
    await expect.poll(() => stopped!.textContent(), patient).toContain('Your address stays as it was.')
    await focus(fresh).toBe('H1 Keep your address')
    await look(fresh, 'new address, stopped')
    await fresh.goto('about:blank')
    await fresh.goto(confirm!)
    await button(fresh, 'Confirm this address').click()
    await fresh.getByText('This link does not work any more.').waitFor()
    await look(fresh, 'new address, link has ended')
    expect(wrong.splice(0)).toEqual([])
  })

  test('of somebody who is signed in', { timeout: 120_000 }, async () => {
    await join(longPerson.replace('Maximiliana', 'Karolina'), longAddress('kim'), { 'blue-door': 'admin' })
    const { page } = await open()
    await page.goto('/sign-in?to=/w/new')
    await page.getByLabel('Mail address').fill('ann@example.com')
    await page.getByLabel('Password', { exact: true }).fill(password)
    await page.keyboard.press('Enter')
    await page.waitForURL('**/w/new')
    await focus(page).toBe('H1 New workspace') // after signing in
    await look(page, 'new workspace')
    await page.getByLabel('Name of the workspace').fill('Red Door')
    await button(page, 'Create workspace').click()
    await page.waitForURL('**/w/red-door')
    await focus(page).toBe('H1 Red Door')

    await lookAt(page, '/', 'your workspaces')
    await lookAt(page, '/w/nowhere', 'a page that does not exist')
    await lookAt(page, '/w/blue-door', 'start of a workspace')
    await page.setViewportSize({ width: 320, height: 720 })
    await button(page, 'Account and appearance').click()
    await look(page, 'the panel of the person', [320])
    await page.keyboard.press('Escape')
    await page.setViewportSize({ width: 1280, height: 720 })
    await button(page, `${longPlace}, choose a workspace`).click()
    await look(page, 'the panel of the workspaces', [1280])

    await lookAt(page, '/w/blue-door/settings/people')
    await button(page, 'Invite people').click()
    await page.getByLabel('Mail addresses').fill('eve@')
    await button(page, 'Send invitation').click()
    await page.getByText('Not an address: eve@').waitFor()
    await look(page, 'inviting')
    await page.getByLabel('Mail addresses').fill(longAddress('kim'))
    await button(page, 'Send invitation').click()
    await page.getByText('belongs to the workspace already').waitFor()
    await look(page, 'results of inviting')
    await button(page, 'Close').click()
    const invitation = { id: 'i', email: longAddress('eve'), role: 'member', expires_at: '2030-01-01T00:00:00Z', link: `${server.address}/invite#copied` }
    const items = [{ email: longAddress('eve'), result: 'sent', invitation }]
    await page.route('**/invitations', route => route.fulfill({ headers: { 'Taskpro-Request-Id': 'r1' }, json: { items } }))
    await button(page, 'Invite people').click()
    await page.getByLabel('Mail addresses').fill(longAddress('eve'))
    await button(page, 'Send invitation').click()
    await page.getByLabel(`Link for ${longAddress('eve')}`, { exact: true }).waitFor()
    await look(page, 'links to copy')
    await button(page, 'Close').click()
    await button(page, /^Change Karolina/).click()
    await page.getByRole('menuitem', { name: 'Remove from workspace' }).click()
    await look(page, 'removing somebody')

    await lookAt(page, '/w/blue-door/settings/general')
    await button(page, 'Delete workspace').click()
    await page.getByRole('dialog').waitFor()
    await look(page, 'deleting a workspace')
    await lookAt(page, '/account/profile')
    await button(page, `Leave workspace ${longPlace}`).click()
    await page.getByRole('dialog').waitFor()
    await look(page, 'leaving a workspace')
    await lookAt(page, '/account/security')
    await lookAt(page, '/account/sessions')
    await button(page, 'Sign out everywhere else').waitFor() // there is another session to look at

    await page.route('**/auth/sign-out', route => route.abort())
    await button(page, `${longPerson}, your account`).click()
    await button(page, 'Sign out').click()
    await page.getByText('The server did not confirm that you are signed out').waitFor()
    await look(page, 'signing out without the server')

    await server.ask(count(`update auth.sessions set confirmed_at = now() - interval '1 hour' where ended_at is null`))
    await page.goto('/account/profile')
    await page.getByLabel('New address').fill(longAddress('ann'))
    await button(page, 'Change address').click()
    await page.getByText('Confirm that it is you').waitFor()
    await look(page, 'the password again')
    await page.keyboard.press('Escape')
    await server.ask(count(`update auth.sessions set ended_at = now() where ended_at is null`))
    await button(page, 'Change address').click()
    await page.getByText('You were signed out').waitFor()
    await look(page, 'signing in again')

    const headers = { 'Taskpro-Request-Id': 'r1', 'Content-Type': 'application/problem+json' }
    await page.route('**/api/v1/me', route => route.fulfill({ status: 500, headers, body: '{"code":"internal"}' }))
    await lookAt(page, '/account/profile', 'a page that failed')
    await page.getByText('Request r1').waitFor()
    expect(wrong.splice(0)).toEqual([])
    expect(seen.length).toBeGreaterThan(35)
  })

  test('projects, their settings and their dialogs', { timeout: 120_000 }, async () => {
    const guest = longPerson.replace('Maximiliana', 'Gerda')
    await join(longPerson.replace('Maximiliana', 'Philippa'), longAddress('pia'), { 'blue-door': 'member' })
    await join(guest, longAddress('gerda'), { 'blue-door': 'guest' })
    const { page } = await signIn('ann@example.com', '/w/blue-door')
    await lookAt(page, '/w/blue-door/projects', 'projects, none yet')
    await button(page, 'Create project').click()
    await page.getByLabel('Key', { exact: true }).fill('1')
    await page.getByRole('dialog').getByRole('button', { name: 'Create project' }).click()
    await page.getByText('Give the project a name').waitFor()
    await look(page, 'new project with faults')
    await page.getByLabel('Name of the project').fill(longPlace)
    await page.getByLabel('Key', { exact: true }).fill('LONGPLACE1')
    await page.getByLabel('Name of the project').press('Enter')
    await page.waitForURL('**/p/LONGPLACE1')
    await focus(page).toBe(`H1 ${longPlace}`)
    await look(page, 'a project')
    await page.setViewportSize({ width: 1280, height: 720 })
    await button(page, 'New task in To do').click()
    for (const title of [`${longWord} ${longPlace} `.repeat(3).trim(), 'Short']) {
      await page.keyboard.type(title)
      await page.keyboard.press('Enter')
    }
    await page.locator('[data-card]').nth(1).waitFor()
    await look(page, 'a line for new tasks')
    await page.keyboard.press('Escape')
    // Everything that a card can show at once.
    await server.ask(count(`insert into labels (workspace_id, name, color) select id, n || ' ${longWord.slice(0, 38)}', 'red' from workspaces, generate_series(1, 4) n where slug = 'blue-door'`))
    await server.ask(count(`insert into task_labels (workspace_id, project_id, task_id, label_id) select t.workspace_id, t.project_id, t.id, l.id from tasks t, labels l where t.number = 1 and l.workspace_id = t.workspace_id`))
    await server.ask(count(`update tasks set priority = 4, due_date = '2026-01-05', assignee_id = created_by where number = 1`))
    await lookAt(page, '/w/blue-door/p/LONGPLACE1?task=LONGPLACE1-1', 'a board')
    await page.setViewportSize({ width: 1280, height: 720 })
    await page.locator('[data-card]').first().focus()
    await page.keyboard.press('m')
    await page.getByRole('dialog').waitFor()
    await look(page, 'moving a task')
    await page.keyboard.press('Escape')
    await lookAt(page, '/w/blue-door/p/LONGPLACE1?layout=list&columns=key,status,labels,due_date&sort=-priority,due_date', 'a list')
    await page.setViewportSize({ width: 1280, height: 720 })
    await page.locator('[data-cell=due_date]').nth(1).click()
    await page.getByRole('menuitemradio', { name: 'Another day' }).click()
    await page.getByRole('dialog').waitFor()
    await look(page, 'another day', [1280])
    await page.keyboard.press('Escape')
    await lookAt(page, `/w/blue-door/p/LONGPLACE1?layout=list&filter=${encodeURIComponent('[{"field":"priority","op":"in","values":[1]}]')}`, 'a list without a match')

    await lookAt(page, '/w/blue-door/p/LONGPLACE1/settings/people', 'people of a project')
    await button(page, 'Add people').click()
    await page.getByRole('checkbox', { name: 'Gerda' }).check()
    await look(page, 'adding people')
    await page.getByRole('dialog').getByRole('button', { name: 'Add people' }).click()
    await page.getByText(`Guest: ${guest}.`).waitFor()
    await look(page, 'people of a project with a guest')
    await button(page, 'Change who can see it').click()
    await page.getByRole('dialog').waitFor()
    await look(page, 'who can see a project')
    await page.keyboard.press('Escape')
    await button(page, 'Invite a guest').click()
    await page.getByRole('dialog').waitFor()
    await look(page, 'inviting a guest')

    await lookAt(page, '/w/blue-door/p/LONGPLACE1/settings/statuses', 'statuses')
    await button(page, 'Add status').click()
    await page.getByLabel('Name of the status').fill(longWord.slice(0, 40))
    await look(page, 'a new status')
    await page.getByRole('dialog').getByRole('button', { name: 'Add status' }).click()
    await button(page, `Change the status ${longWord.slice(0, 40)}`).click()
    await page.getByRole('menuitem', { name: 'Delete status' }).click()
    await look(page, 'deleting a status')

    await lookAt(page, '/w/blue-door/p/LONGPLACE1/settings/general', 'settings of a project')
    await button(page, 'Delete project').click()
    await page.getByRole('dialog').waitFor()
    await look(page, 'deleting a project')
    await page.keyboard.press('Escape')
    await button(page, 'Archive project').click()
    await button(page, 'Bring project back').waitFor()
    await look(page, 'settings of an archived project')

    // One of each kind, and with 30 their first letters stand in the margin.
    await server.ask(
      count(
        `insert into projects (workspace_id, key, name, visibility, created_by, deleted_at) select w.id, 'K' || n, case when n = 1 then '${longPlace}' else chr(64 + n % 26) || ' project' end, case when n % 7 = 1 then 'private' else 'workspace' end, u.id, case when n = 9 then now() end from generate_series(1, 40) n, workspaces w, auth.users u where w.slug = 'blue-door' and u.email = 'ann@example.com'`,
      ),
    )
    await lookAt(page, '/w/blue-door/projects', 'many projects')
    await page.setViewportSize({ width: 1280, height: 720 })
    const entry = page.getByRole('navigation').first().getByRole('link', { name: 'Y project' })
    expect(await entry.count()).toBe(0) // ten others come before it
    await button(page, 'Y project is a favourite').click()
    await entry.waitFor()
    await page.reload()
    await entry.waitFor()
    expect(wrong.splice(0)).toEqual([])
  })
})

test('two people in the same settings: each saves only what they changed, and sees what the other did', { timeout: 60_000 }, async () => {
  await server.ask(count(`update workspaces set name = 'Blue Door' where slug = 'blue-door'`))
  await join('Bob Ray', 'bob@example.com', { 'blue-door': 'admin' })
  const settings = '/w/blue-door/settings/general'
  const [ann, bob] = [await signIn('ann@example.com', settings), await signIn('bob@example.com', settings)]
  const save = async ({ page }: typeof ann) => {
    const answer = page.waitForResponse(r => r.request().method() === 'PATCH')
    await button(page, 'Save workspace').click()
    expect((await answer).status()).toBe(200)
  }
  await bob.page.getByLabel('Name of the workspace').fill('Green Door')
  await bob.page.getByLabel('Part of the address').fill('green-door')
  await save(bob)
  await ann.page.getByLabel('Members may create projects').click()
  await save(ann)
  const now = `select concat_ws(' ', name, slug, members_create_projects) from workspaces where slug <> 'red-door'`
  expect(await server.ask(now)).toBe('Green Door green-door f')
  // The answer has brought what Bob did.
  await expect.poll(() => ann.page.getByLabel('Name of the workspace').inputValue(), patient).toBe('Green Door')

  // What somebody is typing stays, and the field beside it follows.
  await bob.page.getByLabel('Part of the address').fill('blue-door')
  await ann.page.getByLabel('Name of the workspace').fill('Yellow Door')
  await save(ann)
  await comeBack(bob.page, () => bob.page.getByLabel('Name of the workspace').inputValue()).toBe('Yellow Door')
  expect(await bob.page.getByLabel('Part of the address').inputValue()).toBe('blue-door')
  await save(bob)
  expect(await server.ask(now)).toBe('Yellow Door blue-door f')

  // The same in the profile of one person in two tabs.
  const [one, two] = [await signIn('bob@example.com', '/account/profile'), bob]
  await two.page.goto('/account/profile')
  await one.page.getByLabel('Your name').fill('Robert Ray')
  await button(one.page, 'Save profile').click()
  await one.page.getByText('Profile saved').waitFor()
  await two.page.getByLabel('Time zone').fill('Europe/Berlin')
  await button(two.page, 'Save profile').click()
  await two.page.getByText('Profile saved').waitFor()
  expect(await server.ask(`select name || ' ' || timezone from auth.users where email = 'bob@example.com'`)).toBe('Robert Ray Europe/Berlin')
  expect([ann.faults, bob.faults, one.faults]).toEqual([[], [], []])
})

test('two steps back in the history show the settings of that workspace, and deleting asks for the name each time', { timeout: 60_000 }, async () => {
  const { page, faults } = await signIn('ann@example.com', '/w/red-door/settings/general')
  await page.setViewportSize({ width: 1280, height: 720 })
  await button(page, 'Red Door, choose a workspace').click()
  await page.getByRole('link', { name: 'Yellow Door' }).click()
  await page.getByRole('link', { name: 'Settings' }).click()
  const name = page.getByLabel('Name of the workspace')
  await expect.poll(() => name.inputValue(), patient).toBe('Yellow Door')
  await name.fill('Purple Door') // which must not reach the other workspace
  await page.evaluate(() => history.go(-2))
  await page.waitForURL('**/w/red-door/settings/general')
  await expect.poll(() => name.inputValue(), patient).toBe('Red Door')

  const dialog = page.getByRole('dialog')
  await button(page, 'Delete workspace').click()
  await dialog.getByLabel('Name of the workspace').fill('Red Door')
  await button(page, 'Keep workspace').click()
  await dialog.waitFor({ state: 'detached' })
  await button(page, 'Delete workspace').click()
  expect(await dialog.getByLabel('Name of the workspace').inputValue()).toBe('')
  await dialog.getByLabel('Name of the workspace').fill('Red Door')
  await page.keyboard.press('Enter')
  await page.waitForURL('**/w/blue-door')
  await page.getByText('The workspace "Red Door" is deleted').waitFor()
  await focus(page).toBe('H1 Yellow Door')
  expect(faults).toEqual([])
})

test('nobody is offered a new workspace who may not make one', { timeout: 60_000 }, async () => {
  const { page } = await signIn('bob@example.com', '/w/blue-door')
  await button(page, 'Account and appearance').click()
  await page.getByRole('link', { name: 'Your account' }).waitFor()
  expect(await page.getByRole('link', { name: 'New workspace' }).count()).toBe(0)
  await page.goto('/w/new')
  await page.getByText('This page does not exist, or you may not see it').waitFor()

  await page.goto('/account/profile')
  await button(page, 'Leave workspace Yellow Door').click()
  await button(page, 'Leave workspace').click()
  const none = 'Somebody who works in one can invite you.'
  await page.getByText(none).waitFor()
  await page.goto('/')
  await page.getByText(none).waitFor()
  expect(await page.getByRole('link', { name: 'New workspace' }).count()).toBe(0)
})

test('whoever was removed sees nothing of the workspace after the next request', { timeout: 60_000 }, async () => {
  await join('Cy Fox', 'cy@example.com', { 'blue-door': 'member' })
  const { page, faults } = await signIn('cy@example.com', '/w/blue-door/settings/people')
  await page.getByText('ann@example.com').waitFor()
  await server.ask(count(`update workspace_members set removed_at = now() where user_id = (select id from auth.users where name = 'Cy Fox')`))
  await comeBack(page, () => page.getByText('This page does not exist, or you may not see it').count()).toBe(1)
  expect(await page.locator('body').innerText()).not.toMatch(/ann@|Yellow Door/)
  await page.getByRole('link', { name: 'Go to the start' }).click()
  await page.getByText('You do not belong to a workspace').waitFor()
  expect(faults).toEqual([])
})

test.each([
  ['Invite', '/w/blue-door/settings/people', 'Invite people'],
  ['Delete', '/w/blue-door/settings/general', 'Delete workspace'],
  ['Leave', '/account/profile', 'Leave workspace Yellow Door'],
])('the dialog %s opens after its script did not arrive once', { timeout: 60_000 }, async (part, path, name) => {
  const { page } = await signIn('ann@example.com', path)
  const script = `**/assets/${part}-*.js`
  await page.route(script, route => route.abort())
  await button(page, name).click()
  await page.getByText('The program for this page did not arrive').waitFor()

  let arrive = () => {}
  await page.unroute(script)
  await page.route(script, async route => {
    await new Promise<void>(done => (arrive = done))
    await route.continue()
  })
  await button(page, 'Try again').click()
  await expect.poll(() => button(page, name).getAttribute('aria-busy'), patient).toBe('true')
  arrive()
  await page.getByRole('dialog').waitFor()
})
