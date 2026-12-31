import { useQueryClient, useSuspenseQueries, useSuspenseQuery } from '@tanstack/react-query'
import { useMemo, useRef, useState, type ReactNode } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import type { CommentItem } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { useDialog } from '../../api/useDialog'
import { Text } from '../../editor/Text'
import type { Writer } from '../../editor/Writer'
import { Button, IconButton } from '../../ui/Button'
import { Moment } from '../../ui/Moment'
import { Face } from '../../ui/small'
import { say } from '../../ui/messages'
import { opens } from '../../ui/opens'
import { createStore } from '../../ui/store'
import { isExtra, useFieldName, useValueText, type AnyField } from '../tasks'
import { entriesOf, type Entry } from './history'
import { CommentField } from './CommentField'
import { Saved } from './Saved'
import { useAround, type Open } from './parts'
import { useDraft } from './useDraft'

const CommentMenu = opens(() => import('./CommentMenu').then(m => m.CommentMenu))
const loadDelete = () => import('./DeleteComment').then(m => m.DeleteComment)
/** For every task, until the page is loaded again. */
const onlyComments = createStore(false)

type Rights = { mayWrite: boolean; mayModerate: boolean; mayAttach: boolean }

/** What was said and what has happened, in one line of time, the newest at the end. */
export function Stream({ mayWrite, mayModerate, mayAttach, ...open }: Open & Rights) {
  const { workspace, task } = open
  const [{ data: comments }, { data: history }] = useSuspenseQueries({ queries: [queries.comments(workspace.id, task.id), queries.history(workspace.id, task.id)] })
  const { id: me } = useSuspenseQuery(queries.me).data
  const isOnly = onlyComments.use()
  const entries = useMemo(() => entriesOf(history), [history])
  const all = [...(isOnly ? [] : entries.map(e => ({ at: e.at, id: String(e.seq), entry: e }))), ...comments.map(c => ({ at: c.created_at, id: c.id, comment: c }))].sort(
    (a, b) => Date.parse(a.at) - Date.parse(b.at),
  )
  return (
    <>
      <Button aria-pressed={isOnly} onClick={() => onlyComments.set(old => !old)}>
        <FormattedMessage id={isOnly ? 'stream.all' : 'stream.only'} />
      </Button>
      <ol className="mt-2 grid gap-1">
        {all.map(one => (
          <li key={one.id} className="grid grid-cols-[minmax(0,1fr)] py-[0.375rem]" data-comment={'comment' in one ? one.id : undefined}>
            {'comment' in one ? <Comment {...open} comment={one.comment} isMine={one.comment.author_id === me && mayWrite} {...{ mayModerate, mayAttach }} /> : <Happened {...open} entry={one.entry} />}
          </li>
        ))}
      </ol>
      {!all.length && (
        <p className="text-muted">
          <FormattedMessage id="stream.empty" />
        </p>
      )}
    </>
  )
}

function Comment({ comment, isMine, mayModerate, mayAttach, ...open }: Open & { comment: CommentItem; isMine: boolean; mayModerate: boolean; mayAttach: boolean }) {
  const { workspace, task, words, isPage } = open
  const { id, author_id, external_author, body, created_at, edited_at } = comment
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const around = useAround(open)
  const writer = useRef<Writer>(null)
  const more = useRef<HTMLButtonElement>(null)
  const draft = useDraft(`edit:${id}`, () => writer.current?.read() ?? '')
  const dialog = useDialog(loadDelete)
  const [isDeleting, setDeleting] = useState(false)
  const name = external_author ?? words.people.get(author_id)?.name ?? formatMessage({ id: 'history.somebody' })
  const close = (sent?: string) => {
    draft.end(sent)
    requestAnimationFrame(() => document.activeElement === document.body && more.current?.focus())
  }
  type From = Parameters<typeof draft.begin>[0]
  const discard = (from: From, isChanged: boolean) => {
    close()
    if (isChanged) say(<FormattedMessage id="draft.discarded" />, { name: <FormattedMessage id="action.undo" />, run: () => draft.begin(from) })
  }
  /** Begun from a text that somebody has changed since, perhaps on the phone. That must not go away in silence. */
  const older = isMine && draft.saved && draft.saved.base.text !== body ? draft.saved : undefined
  const send = async (body: string) => {
    const now = await ask('PATCH /workspaces/{workspace_id}/comments/{id}', { path: { workspace_id: workspace.id, id }, body: { body } })
    client.setQueryData(queries.comments(workspace.id, task.id).queryKey, old => old?.map(c => (c.id === id ? now : c)))
  }
  return (
    <>
      <div className="flex min-h-[1.75rem] items-center gap-2">
        <Face name={name} picture={external_author ? undefined : words.people.get(author_id)?.picture} />
        <strong className="min-w-0 truncate">{name}</strong>
        <span className="text-small text-muted">
          <Moment at={created_at} />
          {edited_at && (
            <>
              {' · '}
              <FormattedMessage id="comment.changed" />
            </>
          )}
        </span>
        {(isMine || mayModerate) && !draft.open && (
          <span className="ms-auto">
            <CommentMenu
              name={formatMessage({ id: 'comment.more' }, { name })}
              trigger={<IconButton ref={more} icon="dots-three" name={formatMessage({ id: 'comment.more' }, { name })} />}
              onEdit={isMine && !older ? () => draft.begin(draft.saved ?? { text: body, base: { version: 0, text: body } }) : undefined}
              onDelete={() => {
                void dialog.load()
                setDeleting(true)
              }}
            />
          </span>
        )}
      </div>
      {draft.open ? (
        <CommentField
          {...{ workspace, task, words, isPage, draft, writer, mayAttach }}
          isOld
          label={formatMessage({ id: 'comment.name' })}
          action={<FormattedMessage id="action.save" />}
          onSend={send}
          onDone={close}
          onCancel={() => {
            const text = writer.current!.read()
            discard({ text, base: draft.open!.base }, text !== draft.open!.base.text)
          }}
        />
      ) : (
        <Text text={body} {...around} />
      )}
      {older && <Saved draft={older} onContinue={() => draft.begin(older)} onDiscard={() => discard(older, true)} />}
      {dialog.show({ workspace: workspace.id, task: task.id, comment: id, open: isDeleting, onClose: () => setDeleting(false) })}
    </>
  )
}

/** An entry of the history as a sentence. */
function Happened({ entry: { who, kind, changes, isTextChanged, at, link }, project, words }: Open & { entry: Entry }) {
  const { formatMessage, formatList } = useIntl()
  const textOf = useValueText(project, words)
  const fieldName = useFieldName(project)
  const nameOf = (labels: string[]) => ({ count: labels.length, labels: textOf('label_ids', labels) })
  const parts = Object.entries(changes).map(([name, [old, now]]) => {
    const field = name as AnyField
    if (field === 'label_ids') {
      const [before, after] = [old as string[], now as string[]]
      const [on, off] = [after.filter(l => !before.includes(l)), before.filter(l => !after.includes(l))]
      return [on.length && formatMessage({ id: 'history.labels.add' }, nameOf(on)), off.length && formatMessage({ id: 'history.labels.remove' }, nameOf(off))]
    }
    const values = { old: textOf(field, old), now: textOf(field, now) }
    if (field === 'title') return formatMessage({ id: 'history.title' }, values)
    if (field === 'parent_id') return formatMessage({ id: now ? 'history.parent' : 'history.parent.none' })
    const of = isExtra(field) ? `“${fieldName(field)}”` : formatMessage({ id: `history.field.${field}` })
    const isEmpty = (value: unknown) => value === null || (field === 'priority' && value === 0)
    return formatMessage({ id: isEmpty(old) ? 'history.set' : isEmpty(now) ? 'history.removed' : 'history.from' }, { field: of, ...values })
  })
  if (isTextChanged) parts.push(formatMessage({ id: 'history.description' }))
  const name: ReactNode = (who && words.people.get(who)?.name) ?? <FormattedMessage id="history.somebody" />
  const what = kind === 'changed' ? formatList(parts.flat().filter(p => typeof p === 'string')) : formatMessage({ id: `history.${kind}` }, link)
  return (
    <p className="text-small text-muted">
      <FormattedMessage id="history.sentence" values={{ who: name, what }} />
      {' · '}
      <Moment at={at} />
    </p>
  )
}
