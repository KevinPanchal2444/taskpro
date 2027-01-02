import { afterAll, beforeAll, expect, test } from 'vitest'
import { button, count, looking, password, patient, type Looking } from './look'

let server: Looking
beforeAll(async () => void (server = await looking()), 300_000)
afterAll(() => server?.stop())

const settings = 'select min_password_length, totp_required, password_sign_in, security_log_days, who_creates_workspaces, name from auth.instance_settings'

test('an administrator finds out why mails are missing, and sets how everybody signs in', { timeout: 240_000 }, async () => {
  const { page } = await server.open()
  await server.setUp(page)
  await page.setViewportSize({ width: 1280, height: 720 })
  await server.join('Bob Ray', 'bob@example.com', { 'blue-door': 'member' })

  // The mail server has refused the last mail, and a job has failed.
  await server.ask(
    count(`insert into river.river_job (kind, queue, state, attempt, max_attempts, args, finalized_at, attempted_at, errors) values
      ('send_mail', 'now', 'cancelled', 1, 25, '{"mail": "invitation"}', now(), now(), array[jsonb_build_object('at', now(), 'attempt', 1, 'error', 'JobCancelError: mail.example.com:465 refuses the password (535)', 'trace', '')]),
      ('a_new_kind', 'default', 'discarded', 3, 3, '{}', now(), now(), array[jsonb_build_object('at', now(), 'attempt', 3, 'error', 'no room', 'trace', '')])`.replaceAll(/\s+/g, ' ')),
  )
  await server.ask(count(`update auth.instance_settings set setup_completed_at = now() - interval '3 days'`))
  await page.goto('/admin/state')
  await page.getByText('Mails do not go out').waitFor()
  await page.getByText('mail.example.com:465 refuses the password (535)').waitFor()
  await page.getByText('There is no backup', { exact: true }).waitFor()
  await server.look(page, 'administration, state')
  // The mail server works by now, so the test mail arrives and the page says so by itself.
  await button(page, 'Send a test mail').click()
  await page.getByText('A test mail is on its way to ann@example.com').waitFor()
  expect((await server.mail()).text).toContain('ann@example.com')
  await expect.poll(() => page.locator('[data-trouble=mail]').count(), { timeout: 15_000 }).toBe(0)
  await page.locator('[data-right=mail]').getByText('The last one went out:').waitFor()

  await page.getByRole('link', { name: 'See the jobs' }).click()
  await page.getByText('Mail: invitation to a workspace').waitFor()
  await server.look(page, 'administration, jobs')
  await button(page, 'Run again: A job that this page does not know: a_new_kind').click()
  await page.getByText('The job runs again').waitFor()
  await expect.poll(() => page.locator('[data-job=a_new_kind]').getByRole('button').count(), patient).toBe(0)

  await page.getByRole('link', { name: 'Sign-in' }).click()
  await page.getByText('2 people have none yet and set one up at the next sign-in.').waitFor()
  await server.look(page, 'administration, sign-in')
  const length = page.getByLabel('Shortest password')
  await length.fill('5')
  await button(page, 'Save rules').click()
  await page.getByText('Expected a number from 8 to 64').waitFor()
  await length.fill('12')
  await page.getByLabel('People can sign in with a password').uncheck()
  await button(page, 'Save rules').click()
  await page.getByText('Without a provider that is switched on').waitFor()
  await page.getByLabel('People can sign in with a password').check()
  await page.getByLabel('Everybody who signs in with a password needs a second step').check()
  await button(page, 'Save rules').click()
  await page.getByText('The settings are saved').waitFor()

  await page.getByRole('link', { name: 'Settings' }).click()
  await page.getByLabel('Name of the server').fill('Water works')
  await page.getByLabel('Everybody', { exact: true }).check()
  await page.getByLabel('Days in the security log').fill('90')
  await server.look(page, 'administration, settings')
  await button(page, 'Save settings').click()
  await expect.poll(() => server.ask(`select to_json(x)::text from (${settings}) x`), patient).toBe('{"min_password_length":12,"totp_required":true,"password_sign_in":true,"security_log_days":90,"who_creates_workspaces":"everyone","name":"Water works"}')

  // The page where somebody chooses a password says the number that holds, and Bob sets up a second step.
  await page.goto('/account/security')
  await page.getByText('At least 12 characters.').waitFor()
  const { page: bob } = await server.open()
  await bob.goto('/sign-in')
  await bob.getByLabel('Mail address').fill('bob@example.com')
  await bob.getByLabel('Password', { exact: true }).fill(password)
  await bob.keyboard.press('Enter')
  await bob.getByText(/authenticator|second step/i).first().waitFor()

  await page.goto('/admin/security-log')
  await page.getByText('Shortest password: 15 characters, now 12').waitFor()
  await page.getByText('Second step needed by everybody').waitFor()
  await server.look(page, 'administration, log of the settings')
  server.nothingWrong(4)
})
