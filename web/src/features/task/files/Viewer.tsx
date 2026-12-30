import { useEffect, useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { contentOf, isPicture } from '../../../api/files'
import type { FileItem } from '../../../api/gen/types'
import { Button, buttonLooks, plainClass } from '../../../ui/Button'
import { Dialog } from '../../../ui/Dialog'
import { Icon } from '../../../ui/Icon'
import { announce } from '../../../ui/messages'
import { viewing } from './viewing'

type Props = { workspace: string; files: FileItem[]; id: string; name: string; isOpen: boolean }

const close = () => viewing.set(old => ({ ...old, isOpen: false }))

/** One picture large, with the others of the task before and after it. The arrow keys turn them, Esc closes. */
export function Viewer({ workspace, files, id, name, isOpen }: Props) {
  const { formatMessage } = useIntl()
  const [failed, setFailed] = useState('')
  const all = files.filter(isPicture)
  const at = all.findIndex(f => f.id === id) // -1: a text shows a picture of which the task does not know any more, or not yet
  const count = all.length
  const hasOthers = at >= 0 && count > 1
  const turn = (step: number) => {
    const to = (at + step + count) % count
    const { id, name } = all[to]!
    viewing.set(old => ({ ...old, id, name }))
    announce(formatMessage({ id: 'file.viewer.now' }, { name, at: to + 1, count }))
  }
  useEffect(() => {
    if (!isOpen || !hasOthers) return
    const press = (e: KeyboardEvent) => {
      const step = { ArrowLeft: -1, ArrowRight: 1 }[e.key]
      if (step && !e.ctrlKey && !e.metaKey && !e.altKey) turn(step)
    }
    addEventListener('keydown', press)
    return () => removeEventListener('keydown', press)
  })
  const address = contentOf(workspace, id)
  return (
    <Dialog title={<span className="block truncate" title={name}>{name}</span>} open={isOpen} onClose={close} whole>
      <div className="grid min-h-0 place-items-center">
        {failed === id ? (
          <p>
            <FormattedMessage id="file.viewer.failed" />
          </p>
        ) : (
          <img key={id} src={address} alt={name} className="size-full min-h-0 object-scale-down" onError={() => setFailed(id)} />
        )}
      </div>
      <div className="flex flex-wrap items-center gap-2 *:min-h-[2.25rem] max-medium:*:min-h-[2.75rem]">
        {hasOthers && (
          <>
            <button type="button" className={plainClass} aria-label={formatMessage({ id: 'file.viewer.before' })} onClick={() => turn(-1)}>
              <Icon name="caret-left" />
            </button>
            <span className="inline-grid place-items-center text-muted tabular-nums">
              <FormattedMessage id="file.viewer.at" values={{ at: at + 1, count }} />
            </span>
            <button type="button" className={plainClass} aria-label={formatMessage({ id: 'file.viewer.after' })} onClick={() => turn(1)}>
              <Icon name="caret-left" className="rotate-180 text-[1.125rem]" />
            </button>
          </>
        )}
        <a className={`${buttonLooks.normal} ms-auto`} href={address} download={name}>
          <FormattedMessage id="file.download" />
        </a>
        <Button onClick={close}>
          <FormattedMessage id="action.close" />
        </Button>
      </div>
    </Dialog>
  )
}
