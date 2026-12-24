import { useEffect, useRef, useSyncExternalStore, type ReactNode } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { Navigation } from './Navigation'

const narrow = matchMedia('(max-width: 767px)')
const watchNarrow = (watcher: () => void) => {
  narrow.addEventListener('change', watcher)
  return () => narrow.removeEventListener('change', watcher)
}

type Props = {
  /** Name of the workspace. */
  place: string
  entries: ReactNode
  /** The task beside the page. `open` is its key; the panel stays drawn while it slides away. */
  task?: { open?: string; title?: string; panel: ReactNode; onClose: () => void }
  /** For the board, whose cards lie on the ground. */
  onGround?: boolean
  children: ReactNode
}

export function Frame({ place, entries, task, onGround, children }: Props) {
  const { formatMessage } = useIntl()
  const open = task?.open
  const covered = useSyncExternalStore(watchNarrow, () => narrow.matches) && !!open

  useFocus(open)
  useEffect(() => {
    const press = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && open && !e.defaultPrevented && !document.querySelector('[role="dialog"], [role="menu"]')) task?.onClose()
    }
    addEventListener('keydown', press)
    return () => removeEventListener('keydown', press)
  })

  return (
    <>
      <a className="button main skip" href="#main">
        <FormattedMessage id="navigation.skip" />
      </a>
      <div className={`frame ${open ? 'open' : ''}`}>
        <Navigation place={place} inert={covered}>
          {entries}
        </Navigation>
        <main id="main" tabIndex={-1} className={onGround ? 'on-ground' : ''} inert={covered}>
          {children}
        </main>
        {task && (
          <aside className="task" aria-label={task.title ?? formatMessage({ id: 'navigation.task' })} inert={!open}>
            <div>{task.panel}</div>
          </aside>
        )}
      </div>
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
