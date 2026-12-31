import { useLayoutEffect, useRef, type RefObject } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { Reason } from '../../../api/Reason'
import { RequestFault } from '../../../api/request'
import { Button } from '../../../ui/Button'
import { Wrong } from '../../../ui/fields'
import { retry } from './sending'
import { cancel, type Upload } from './store'
import { useSize } from '../../../ui/useSize'

/** Files on their way, and those that did not arrive. When a line goes that has the focus, `button` gets it. */
export const Lines = ({ lines, button }: { lines: Upload[]; button: RefObject<HTMLButtonElement | null> }) => (
  <ul className="mb-2">
    {lines.map(u => (
      <Line key={u.id} upload={u} onGone={() => queueMicrotask(() => document.activeElement === document.body && button.current?.focus())} />
    ))}
  </ul>
)

function Line({ upload: { id, file, part, state, fault, most }, onGone }: { upload: Upload; onGone: () => void }) {
  const { formatMessage, formatNumber } = useIntl()
  const size = useSize()
  const row = useRef<HTMLLIElement>(null)
  const leave = useRef(onGone)
  // A file that arrives takes the button "Cancel" away, on which somebody may stand.
  useLayoutEffect(() => {
    const [own, gone] = [row.current!, leave.current]
    return () => void (own.contains(document.activeElement) && gone())
  }, [])
  const isTooLarge = fault instanceof RequestFault && fault.code === 'too_large'
  const end = () => cancel(u => u.id === id)
  return (
    <li ref={row} className="flex min-h-[2.75rem] flex-wrap items-center gap-x-3 gap-y-1 py-1" data-upload={state}>
      <span className="min-w-[8rem] flex-1 truncate" title={file.name}>
        {file.name}
      </span>
      {state === 'failed' ? (
        <>
          {isTooLarge || (
            <Button onClick={() => retry(id)} aria-label={formatMessage({ id: 'file.again' }, { name: file.name })}>
              <FormattedMessage id="action.try_again" />
            </Button>
          )}
          <Button onClick={end} aria-label={formatMessage({ id: 'file.dismiss.this' }, { name: file.name })}>
            <FormattedMessage id="file.dismiss" />
          </Button>
          <div role="alert" className="basis-full *:items-start *:p-0">
            <Wrong>{isTooLarge ? <FormattedMessage id="file.too_large" values={{ size: size(file.size), most: size(most) }} /> : <Reason fault={fault} />}</Wrong>
          </div>
        </>
      ) : (
        <>
          <progress className="w-[6rem]" value={part} aria-label={file.name} />
          <span className="w-[2.5rem] text-end text-small text-muted tabular-nums">{formatNumber(part, { style: 'percent' })}</span>
          <Button onClick={end} aria-label={formatMessage({ id: 'file.cancel' }, { name: file.name })}>
            <FormattedMessage id="action.cancel" />
          </Button>
        </>
      )}
    </li>
  )
}
