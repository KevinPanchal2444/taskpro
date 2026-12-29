import { useRef, useState, type ReactNode, type RefObject } from 'react'
import { FormattedMessage } from 'react-intl'
import { Reason } from '../../api/Reason'
import { Writer, type Writer as WriterHandle } from '../../editor/Writer'
import { Button } from '../../ui/Button'
import { Wrong } from '../../ui/fields'
import { useAround, type Open } from './parts'
import type { useDraft } from './useDraft'
import { useProjectPeople } from './useProjectPeople'

type Props = Pick<Open, 'workspace' | 'task' | 'words' | 'isPage'> & {
  label: string
  action: ReactNode
  draft: ReturnType<typeof useDraft>
  /** The caller makes it with the draft, which has to read the text. */
  writer: RefObject<WriterHandle | null>
  onSend: (text: string) => Promise<unknown>
  onDone: () => void
  onCancel: () => void
}

/** The field for a new comment, and for one that is being changed. */
export function CommentField({ label, action, draft, writer, onSend, onDone, onCancel, ...open }: Props) {
  const { nameOf } = useAround(open)
  const people = useProjectPeople(open.workspace.id, open.task.project_id)
  const button = useRef<HTMLButtonElement>(null)
  const [isSending, setSending] = useState(false)
  const [fault, setFault] = useState<ReactNode>()
  const send = async () => {
    const text = writer.current!.read()
    if (isSending) return
    if (!text.trim()) return writer.current!.focus()
    if (text === draft.open!.base.text) return onDone()
    setSending(true)
    setFault(undefined)
    try {
      await onSend(text)
      onDone()
    } catch (e) {
      setFault(<Reason fault={e} changing />)
      setSending(false)
    }
  }
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
      <Writer
        key={draft.open!.key}
        ref={writer}
        start={draft.open!.text}
        onChange={draft.note}
        isSent={isSending}
        onSend={() => void send()}
        onLeave={() => button.current?.focus()}
        {...{ label, people, nameOf }}
      />
      <div role="alert" className="*:items-start *:p-0">
        {fault && <Wrong>{fault}</Wrong>}
      </div>
      <div className="flex gap-2 *:min-h-[2.25rem] max-medium:*:min-h-[2.75rem]">
        <Button ref={button} kind="main" working={isSending} onClick={() => void send()}>
          {action}
        </Button>
        <Button onClick={onCancel}>
          <FormattedMessage id="action.cancel" />
        </Button>
      </div>
    </div>
  )
}
