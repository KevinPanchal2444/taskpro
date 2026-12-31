import { useRef, useState } from 'react'
import { useIntl } from 'react-intl'
import { Reason } from '../../api/Reason'
import { Button } from '../../ui/Button'
import { Wrong } from '../../ui/fields'

export const tables = '.csv,.tsv,.txt,text/csv,text/tab-separated-values,text/plain'
export const archives = '.zip,application/zip'

/** The button that takes a file, how much of it has gone, and why it did not arrive. */
export function ChooseFile({ onChoose, part, isNewer, accept }: { onChoose: (file: File) => Promise<unknown>; part?: number; isNewer?: boolean; accept: string }) {
  const { formatMessage, formatNumber } = useIntl()
  const input = useRef<HTMLInputElement>(null)
  const [isSending, setSending] = useState(false)
  const [fault, setFault] = useState<unknown>()
  const name = formatMessage({ id: isNewer ? 'import.file.newer' : 'import.file.choose' })
  const send = async (file: File) => {
    setFault(undefined)
    setSending(true)
    try {
      await onChoose(file)
    } catch (e) {
      setFault(e)
    } finally {
      setSending(false)
    }
  }
  return (
    <>
      <input
        ref={input}
        type="file"
        accept={accept}
        hidden
        aria-label={name}
        onChange={e => {
          const [file] = e.target.files!
          if (file) void send(file)
          e.target.value = '' // so that the same one can be chosen again
        }}
      />
      <Button icon="plus" kind={isNewer ? undefined : 'main'} working={isSending} onClick={() => input.current!.click()}>
        {name}
        {isSending && part !== undefined && ` ${formatNumber(part, { style: 'percent' })}`}
      </Button>
      <div role="alert" className="*:px-0 *:pt-2">
        {!!fault && (
          <Wrong>
            <Reason fault={fault} changing />
          </Wrong>
        )}
      </div>
    </>
  )
}
