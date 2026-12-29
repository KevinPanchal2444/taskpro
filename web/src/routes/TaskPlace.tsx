import { useNavigate } from '@tanstack/react-router'
import { useEffect, useState, type ComponentType } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { Area } from '../api/Area'
import { RequestFault } from '../api/request'
import { plainClass } from '../ui/Button'
import { Icon } from '../ui/Icon'
import { Loading } from '../ui/Loading'

const loadOpenTask = () => import('./TaskPage').then(m => m.OpenTask)

const waiting = (
  <div className="px-6 pt-12">
    <Loading rows={6} />
  </div>
)

/** What the frame needs for the task beside the page. Its key is `?task=` in the address, and closing takes that away. */
export function useTaskPlace(open: string | undefined) {
  const navigate = useNavigate()
  // While it slides away the task is still drawn.
  const [shown, setShown] = useState(open)
  if (open && open !== shown) setShown(open)
  useEffect(() => {
    if (open) return
    const timer = setTimeout(() => setShown(undefined), 400)
    return () => clearTimeout(timer)
  }, [open])
  const onClose = () => void navigate({ to: '.', search: old => ({ ...old, task: undefined }) })
  return { open, onClose, panel: shown && <Panel key={shown} taskKey={shown} onClose={onClose} /> }
}

/** The button that closes it is there before the task, because it gets the focus. */
function Panel({ taskKey, onClose }: { taskKey: string; onClose: () => void }) {
  const { formatMessage } = useIntl()
  return (
    <div className="relative flex min-h-0 flex-1 flex-col">
      <button
        type="button"
        data-close
        onClick={onClose}
        aria-label={formatMessage({ id: 'action.close' })}
        className={`${plainClass} absolute end-3 top-3 z-1 max-medium:start-1 max-medium:end-auto max-medium:top-1 max-medium:size-[3rem] max-medium:*:text-[1.375rem]`}
      >
        <Icon name="x" className="max-medium:hidden" />
        <Icon name="caret-left" className="medium:hidden" />
      </button>
      <Area failed={<FormattedMessage id="navigation.task_failed" />} loading={waiting}>
        <Lazy taskKey={taskKey} />
      </Area>
    </div>
  )
}

/** Not with `lazy`, which would remember for ever that it failed once. */
function Lazy({ taskKey }: { taskKey: string }) {
  const [loaded, setLoaded] = useState<{ OpenTask?: ComponentType<{ taskKey: string }> }>()
  useEffect(() => {
    let isHere = true
    loadOpenTask().then(
      OpenTask => isHere && setLoaded({ OpenTask }),
      () => isHere && setLoaded({}),
    )
    return () => void (isHere = false)
  }, [])
  if (!loaded) return waiting
  if (!loaded.OpenTask) throw new RequestFault('not_loaded')
  return <loaded.OpenTask taskKey={taskKey} />
}
