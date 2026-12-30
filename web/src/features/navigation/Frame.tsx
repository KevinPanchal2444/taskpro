import { useLocation } from '@tanstack/react-router'
import { useEffect, useRef, useSyncExternalStore, type ReactNode } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { buttonLooks } from '../../ui/Button'
import { Navigation } from './Navigation'

// Not paper: the browser has counted the sheets already, and what is drawn anew would fall off the last one.
const narrow = matchMedia('screen and (max-width: 767px)')
const watchNarrow = (watcher: () => void) => {
  narrow.addEventListener('change', watcher)
  return () => narrow.removeEventListener('change', watcher)
}

const skipClass = 'focus:translate-none fixed! inset-[var(--space-2)_auto_auto_var(--space-2)] z-20 translate-y-[-200%]'
const frameClass =
  'grid min-h-0 flex-1 py-2 pe-2 transition-[grid-template-columns] duration-panel ease-panel max-wide:grid-cols-[4rem_minmax(0,1fr)] max-medium:grid-cols-[minmax(0,1fr)] max-medium:grid-rows-[minmax(0,1fr)_auto] max-medium:p-0'
const mainClass = 'relative overflow-auto outline-0 [transition:background_var(--time-quick)] max-medium:rounded-none medium:@container/page'
const sheetClass = 'rounded-sheet bg-sheet ring ring-line max-medium:pb-[5.5rem] max-medium:ring-0'
const groundClass = 'flex flex-col rounded-sheet bg-transparent max-medium:bg-ground'
const taskClass =
  'min-w-0 overflow-clip ps-2 max-wide:fixed max-wide:inset-y-2 max-wide:end-2 max-wide:z-5 max-wide:w-[min(var(--task-width),100vw)] max-wide:overflow-visible max-wide:transition-[translate] max-wide:duration-panel max-wide:ease-panel max-medium:inset-0 max-medium:w-auto max-medium:p-0'

type Props = {
  /** Name of the workspace, or a button with it. */
  place: ReactNode
  entries: ReactNode
  /** At the lower end of the navigation. On narrow screens the person is in the head of the page. */
  person?: ReactNode
  /** The task beside the page. `open` is its key; the panel stays drawn while it slides away, and is nothing after that. */
  task?: { open?: string; title?: string; panel: ReactNode; onClose: () => void }
  /** For the board, whose cards lie on the ground. */
  onGround?: boolean
  children: ReactNode
}

export const useNarrow = () => useSyncExternalStore(watchNarrow, () => narrow.matches)

export function Frame({ place, entries, person, task, onGround, children }: Props) {
  const { formatMessage } = useIntl()
  const open = task?.open
  const covered = useNarrow() && !!open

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
      <a className={`${buttonLooks.main} ${skipClass}`} href="#main">
        <FormattedMessage id="navigation.skip" />
      </a>
      <div
        className={`${frameClass} ${open ? 'grid-cols-[var(--spine-width)_minmax(0,1fr)_var(--task-width)]' : 'grid-cols-[var(--spine-width)_minmax(0,1fr)_0px]'}`}
        data-task-open={open && ''}
      >
        <Navigation place={place} person={person} inert={covered}>
          {entries}
        </Navigation>
        <main id="main" tabIndex={-1} className={`${mainClass} ${onGround ? groundClass : sheetClass}`} data-on-ground={onGround || undefined} inert={covered}>
          {children}
        </main>
        {task?.panel && (
          <aside
            className={`${taskClass} ${open ? 'max-wide:translate-none max-wide:starting:translate-x-[calc(100%+var(--space-4))] max-medium:starting:translate-x-[100%]' : 'max-wide:translate-x-[calc(100%+var(--space-4))] max-medium:translate-x-[100%]'}`}
            aria-label={task.title ?? formatMessage({ id: 'navigation.task' })}
            inert={!open}
          >
            <div className="flex h-full w-[calc(var(--task-width)-var(--space-2))] flex-col rounded-sheet bg-sheet ring ring-line max-wide:shadow-float max-wide:ring-0 max-medium:w-full max-medium:rounded-none max-medium:shadow-none">
              {task.panel}
            </div>
          </aside>
        )}
      </div>
      <Origin />
    </>
  )
}

/** Below what is printed: where it is from and of which day. */
function Origin() {
  const address = useLocation({ select: l => l.href })
  const { formatDate } = useIntl()
  return (
    <p className="mt-4 hidden border-bs border-line-strong pt-2 text-small wrap-anywhere text-muted print:block">
      {location.origin}
      {address} · {formatDate(new Date(), { dateStyle: 'long' })}
    </p>
  )
}

/** Opening a task takes the focus there; closing it gives the focus back to the task's card or row. */
function useFocus(open: string | undefined) {
  const before = useRef(open)
  useEffect(() => {
    const was = before.current
    before.current = open
    if (open === was) return
    const buttons = [...document.querySelectorAll<HTMLElement>('aside [data-close]')]
    const target = open
      ? buttons.find(b => b.offsetParent)
      : (document.querySelector<HTMLElement>(`[data-open="${was}"]`) ?? document.querySelector<HTMLElement>('main'))
    target?.focus({ preventScroll: true })
  }, [open])
}
