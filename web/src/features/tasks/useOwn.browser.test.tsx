import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { expect, test } from 'vitest'
import { page } from 'vitest/browser'
import type { TaskBody, TaskItem } from '../../api/gen/types'
import { show } from '../../show'
import { useOwn } from './useOwn'

test('a change that comes before the answer to the last one is drawn begins from that answer', async () => {
  let own!: ReturnType<typeof useOwn>
  function Page() {
    const it = useOwn('w')
    return <button onClick={() => void (own = it)}>Take</button>
  }
  show(
    <QueryClientProvider client={new QueryClient()}>
      <Page />
    </QueryClientProvider>,
  )
  await page.getByRole('button').click()

  const drawn = { id: 'one', version: 1, due_date: '2030-01-08', label_ids: [], blocked_by: [] } as unknown as TaskItem
  const bases: number[] = []
  const change = (task: TaskItem, due_date: string) =>
    own(task, { due_date }, version => {
      bases.push(version)
      return Promise.resolve({ ...task, due_date, version: version + 1, seq: 10 + version, subtasks: [], links: [] } as unknown as TaskBody)
    })
  await change(drawn, '2030-01-15')
  await change({ ...drawn, due_date: '2030-01-15' }, '2030-01-16') // its new date is drawn, its new version not yet
  expect(bases).toEqual([1, 2])
  // Somebody else's date stands on the page: the answer from before does not know it, so the server must compare.
  await change({ ...drawn, due_date: '2030-05-05' }, '2030-01-17')
  await change({ ...drawn, due_date: '2030-01-17', version: 9 }, '2030-01-18')
  expect(bases).toEqual([1, 2, 1, 9])
})
