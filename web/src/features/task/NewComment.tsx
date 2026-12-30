import { useQueryClient } from '@tanstack/react-query'
import { useRef } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import { queries } from '../../api/queries'
import { isGone, RequestFault } from '../../api/request'
import type { Writer } from '../../editor/Writer'
import { announce, say } from '../../ui/messages'
import { CommentField } from './CommentField'
import type { Open } from './parts'
import { Saved } from './Saved'
import { useDraft } from './useDraft'

const nothing = { version: 0, text: '' }

/** Always at the lower end. It is one line until somebody writes. */
export function NewComment({ workspace, task, words, isPage, mayAttach }: Open & { mayAttach: boolean }) {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const writer = useRef<Writer>(null)
  const line = useRef<HTMLButtonElement>(null)
  const draft = useDraft(`comment:${task.id}`, () => writer.current?.read() ?? '')
  const close = (sent?: string) => {
    draft.end(sent)
    requestAnimationFrame(() => document.activeElement === document.body && line.current?.focus())
  }
  const discard = (text: string) => {
    close()
    if (text) say(<FormattedMessage id="draft.discarded" />, { name: <FormattedMessage id="action.undo" />, run: () => draft.begin({ text, base: nothing }) })
  }
  const send = async (body: string) => {
    const options = queries.comments(workspace.id, task.id)
    // The files in the text that are not a part of the task yet.
    const inText = new Set([...body.matchAll(/\(file:([0-9a-f-]{36})\)/g)].map(([, id]) => id!))
    const file_ids = [...inText].filter(id => !task.files.some(f => f.id === id))
    const sent = { body, ...(file_ids.length && { file_ids }) }
    const comment = await ask('POST /workspaces/{workspace_id}/tasks/{id}/comments', { path: { workspace_id: workspace.id, id: task.id }, body: sent, idempotencyKey: draft.open!.key }).catch((e: unknown) => {
      // The first version did arrive, only its answer did not. It must be seen, and this one can be sent as another comment.
      if (e instanceof RequestFault && e.code === 'idempotency_mismatch') {
        void client.invalidateQueries({ queryKey: options.queryKey })
        draft.renew(body)
      }
      // Copied from another task, or uploaded more than a day ago.
      throw isGone(e) && file_ids.length ? new RequestFault('files_gone') : e
    })
    client.setQueryData(options.queryKey, old => old && [...old.filter(c => c.id !== comment.id), comment])
    announce(formatMessage({ id: 'comment.sent' }))
    requestAnimationFrame(() => document.querySelector(`[data-comment="${comment.id}"]`)?.scrollIntoView({ block: 'nearest' }))
  }
  return (
    <div className="border-bs border-line px-6 py-3 max-medium:px-4 print:hidden" data-comment-line={draft.open ? 'writing' : ''}>
      {draft.saved && <Saved draft={draft.saved} onContinue={() => draft.begin(draft.saved!)} onDiscard={() => discard(draft.saved!.text)} />}
      {draft.open ? (
        <CommentField
          {...{ workspace, task, words, isPage, draft, writer, mayAttach }}
          label={formatMessage({ id: 'comment.name' })}
          action={<FormattedMessage id="comment.send" />}
          onSend={send}
          onDone={close}
          onCancel={() => discard(writer.current!.read())}
        />
      ) : (
        !draft.saved && (
          <button
            ref={line}
            type="button"
            className="min-h-control-form w-full cursor-text rounded-card bg-sheet px-3 text-muted inset-ring inset-ring-line-strong max-medium:min-h-[3rem]"
            onClick={() => draft.begin({ text: '', base: nothing })}
          >
            <FormattedMessage id="comment.write" />
          </button>
        )
      )}
    </div>
  )
}
