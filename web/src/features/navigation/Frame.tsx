import { Outlet, useLocation } from '@tanstack/react-router'
import { useEffect, useRef, useState, useSyncExternalStore } from 'react'
import { tasks } from '../../demo/tasks'
import { Messages } from '../../ui/messages'
import { MoveTask } from '../tasks/MoveTask'
import { NewTask, openNewTask } from '../tasks/NewTask'
import { TaskPanel } from '../tasks/TaskPanel'
import { useOpenTask } from '../tasks/useOpenTask'
import { Navigation } from './Navigation'

const narrow = matchMedia('(max-width: 767px)')
const watchNarrow = (watcher: () => void) => {
  narrow.addEventListener('change', watcher)
  return () => narrow.removeEventListener('change', watcher)
}

export function Frame() {
  const { open, show } = useOpenTask()
  const all = tasks.use()
  const task = all.find(t => t.key === open)
  // The task stays drawn while its sheet slides away.
  const [last, setLast] = useState(task)
  if (task && task !== last) setLast(task)
  const covered = useSyncExternalStore(watchNarrow, () => narrow.matches) && !!task
  const { pathname } = useLocation()
  const project = /\/p\/(\w+)/.exec(pathname)?.[1]

  useFocus(task?.key)
  useEffect(() => {
    const press = (e: KeyboardEvent) => {
      if (e.defaultPrevented || document.querySelector('[role="dialog"], [role="menu"]')) return
      if (e.key === 'Escape' && open) return show(undefined)
      if (e.ctrlKey || e.metaKey || e.altKey || (e.target as Element).matches('input, textarea, select')) return
      if (e.key === 'c') {
        e.preventDefault()
        openNewTask({ project })
      }
    }
    addEventListener('keydown', press)
    return () => removeEventListener('keydown', press)
  })

  return (
    <>
      <a className="button main skip" href="#main">
        Skip to content
      </a>
      <div className={`frame ${task ? 'open' : ''}`}>
        <Navigation inert={covered} />
        <main id="main" tabIndex={-1} className={project ? 'on-ground' : ''} inert={covered}>
          <Outlet />
        </main>
        <aside className="task" aria-label={last?.title ?? 'Task'} inert={!task}>
          <div>{last && <TaskPanel key={last.key} task={last} onClose={() => show(undefined)} />}</div>
        </aside>
      </div>
      <NewTask />
      <MoveTask />
      <Messages />
    </>
  )
}

/** Opening a task takes the focus there; closing it gives the focus back to the task's card or row. */
function useFocus(open: string | undefined) {
  const before = useRef(open)
  useEffect(() => {
    const was = before.current
    before.current = open
    if (open === was) return
    const buttons = [...document.querySelectorAll<HTMLElement>('.task .shut-wide, .task .shut-narrow')]
    const target = open
      ? buttons.find(b => b.offsetParent)
      : (document.querySelector<HTMLElement>(`[data-card="${was}"], [data-open="${was}"]`) ?? document.querySelector<HTMLElement>('main'))
    target?.focus({ preventScroll: true })
  }, [open])
}
