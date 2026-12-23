import { type FormEvent } from 'react'
import { findTask, projectOf, statuses, tasks, type StatusId } from '../../demo/tasks'
import { Dialog } from '../../ui/Dialog'
import { createStore } from '../../ui/store'
import { move } from './fields'

const moving = createStore<{ key: string; open: boolean }>({ key: '', open: false })
export const openMoveTask = (key: string) => moving.set(() => ({ key, open: true }))

/** The way to move a task without dragging and without knowing the keys. */
export function MoveTask() {
  const { key, open } = moving.use()
  const close = () => moving.set(old => ({ ...old, open: false }))
  const task = findTask(key)
  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    const form = new FormData(e.currentTarget)
    const status = form.get('status') as StatusId
    const first = tasks.get().find(t => t.status === status && t.key !== key && task && projectOf(t) === projectOf(task))
    close()
    move(key, status, form.get('position') === 'top' ? first?.key : undefined)
  }
  const returnTo = () => document.querySelector<HTMLElement>(`[data-card="${key}"]`) ?? document.querySelector<HTMLElement>('.task .more')
  return (
    <Dialog title={`Move ${key}`} open={open} onClose={close} returnTo={returnTo}>
      <form onSubmit={submit}>
        <label className="field">
          Status
          <select name="status" defaultValue={task?.status}>
            {statuses.map(s => (
              <option key={s.id} value={s.id}>
                {s.name}
              </option>
            ))}
          </select>
        </label>
        <label className="field">
          Position
          <select name="position" defaultValue="end">
            <option value="top">At the top</option>
            <option value="end">At the bottom</option>
          </select>
        </label>
        <div className="ends">
          <button type="button" className="button" onClick={close}>
            Cancel
          </button>
          <button className="button main">Move task</button>
        </div>
      </form>
    </Dialog>
  )
}
