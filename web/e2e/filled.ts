import { expect } from 'vitest'
import { person } from './keyboard'
import { start } from './server'

export const password = 'seven quiet harbours'
export type Somebody = Awaited<ReturnType<typeof person>>
export type Filled = Awaited<ReturnType<typeof filled>>

/**
 * A server with the workspace "Blue Door" of Ann Lee, with Bob Ray in it. What would take many steps on the screen is put
 * into the database directly; the screens for it have tests of their own.
 */
export async function filled() {
  const server = await start()

  /** Changes something behind the back of the server. */
  async function put(change: string) {
    const answer = await server.ask(`with changed as (${change} returning 1) select count(*)::text from changed`.replace(/\s+/g, ' '))
    expect(Number(answer), answer).toBeGreaterThan(0)
  }

  /** Signed in, at a wide window, with this page open. */
  async function signIn(email: string, to: string) {
    const somebody = await person(server.browser, server.address)
    await somebody.page.setViewportSize({ width: 1280, height: 720 })
    await somebody.page.goto(`/sign-in?to=${encodeURIComponent(to)}`)
    await somebody.page.getByLabel('Mail address').fill(email)
    await somebody.page.getByLabel('Password', { exact: true }).fill(password)
    await somebody.page.keyboard.press('Enter')
    await somebody.page.waitForURL(url => url.pathname !== '/sign-in')
    await somebody.page.locator('main h1').waitFor()
    return somebody
  }

  /** With "To do", "In progress" and "Done", and this many tasks one after the other in them. */
  async function project(key: string, tasks: number) {
    await put(`insert into projects (workspace_id, key, name, visibility, created_by) select id, '${key}', 'Project ${key}', 'workspace', (select id from auth.users where name = 'Ann Lee') from workspaces`)
    await put(
      `insert into statuses (workspace_id, project_id, name, category, color, position) select p.workspace_id, p.id, s.name, s.category, 'blue', s.position
        from projects p, (values ('To do', 'todo', 1), ('In progress', 'in_progress', 2), ('Done', 'done', 3)) s (name, category, position) where p.key = '${key}'`,
    )
    if (!tasks) return
    await put(
      `insert into tasks (workspace_id, project_id, number, type_id, status_id, title, priority, due_date, rank, created_by)
        select p.workspace_id, p.id, n, (select id from task_types t where t.workspace_id = p.workspace_id and is_default),
          (select id from statuses s where s.project_id = p.id order by position offset n % 3 limit 1), 'Task ' || n, n % 5, date '2030-01-01' + (n * 7) % 11, 'm' || lpad(n::text, 6, '0'), p.created_by
        from projects p, generate_series(1, ${tasks}) n where p.key = '${key}'`,
    )
    await put(`update projects set next_number = ${tasks + 1} where key = '${key}'`)
  }

  const first = await person(server.browser, server.address)
  await first.page.goto(`/setup#${server.setup}`)
  await first.field('Your name', 'Ann Lee')
  await first.field('Mail address', 'ann@example.com')
  await first.field('Password', password)
  await first.press('Enter')
  await first.field('Name of the workspace', 'Blue Door')
  await first.press('Enter')
  await first.arrives('**/w/blue-door')
  await first.page.close()
  await put(`insert into auth.users (name, email, password_hash) select 'Bob Ray', 'bob@example.com', password_hash from auth.users`)
  await put(`insert into workspace_members (workspace_id, user_id, role) select w.id, u.id, 'member' from workspaces w, auth.users u where u.name = 'Bob Ray'`)
  await put(`insert into labels (workspace_id, name, color) select id, unnest(array['Water', 'Roof']), 'blue' from workspaces`)
  return { ...server, put, signIn, project }
}
