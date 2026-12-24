import { type FormEvent } from 'react'
import { findTask, projectOf, statuses, tasks, type StatusId } from '../../demo/tasks'
import { buttonLooks } from '../../ui/Button'
import { Dialog, endsClass } from '../../ui/Dialog'
import { controlClass, fieldClass } from '../../ui/fields'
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
  const returnTo = () => document.querySelector<HTMLElement>(`[data-card="${key}"]`) ?? document.querySelector<HTMLElement>('aside [data-more]')
  return (
    <Dialog title={`Move ${key}`} open={open} onClose={close} returnTo={returnTo}>
      <form onSubmit={submit}>
        <label className={fieldClass}>
          Status
          <select className={controlClass} name="status" defaultValue={task?.status}>
            {statuses.map(s => (
              <option key={s.id} value={s.id}>
                {s.name}
              </option>
            ))}
          </select>
        </label>
        <label className={fieldClass}>
          Position
          <select className={controlClass} name="position" defaultValue="end">
            <option value="top">At the top</option>
            <option value="end">At the bottom</option>
          </select>
        </label>
        <div className={endsClass}>
          <button type="button" className={buttonLooks.normal} onClick={close}>
            Cancel
          </button>
          <button className={buttonLooks.main}>Move task</button>
        </div>
      </form>
    </Dialog>
  )
}
