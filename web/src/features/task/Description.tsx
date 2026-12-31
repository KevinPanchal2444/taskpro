import { useQueryClient } from '@tanstack/react-query'
import { useRef, useState, type ReactNode } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import { previewOf } from '../../api/files'
import type { TaskBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { Reason } from '../../api/Reason'
import { useDialog } from '../../api/useDialog'
import { Text } from '../../editor/Text'
import { Writer, type Writer as WriterHandle } from '../../editor/Writer'
import { Button } from '../../ui/Button'
import { Wrong } from '../../ui/fields'
import { announce, complain, say } from '../../ui/messages'
import { currentOf, useOwn } from '../tasks'
import { whoChanged } from './history'
import { ChooseFiles, Uploads, useTextUploads } from './files/Uploads'
import { Part, useAround, type Open } from './parts'
import { Saved } from './Saved'
import { useDraft } from './useDraft'
import { useProjectPeople } from './useProjectPeople'

const loadConflict = () => import('./Conflict').then(m => m.Conflict)

/** What somebody else has made of the text while this one was written. */
export type Theirs = { task: TaskBody; who?: string; at?: string }

/** The text of a task. Unlike the short fields it has "Save", because half a sentence should not go out to everybody. */
export function Description({ mayEdit, mayAttach, ...open }: Open & { mayEdit: boolean; mayAttach: boolean }) {
  const { workspace, task, words, isPage } = open
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const own = useOwn(workspace.id)
  const around = useAround(open)
  const people = useProjectPeople(workspace.id, task.project_id)
  const writer = useRef<WriterHandle>(null)
  const uploading = useTextUploads(open, writer, true)
  const save = useRef<HTMLButtonElement>(null)
  const edit = useRef<HTMLButtonElement>(null)
  const draft = useDraft(`task:${task.id}`, () => writer.current?.read() ?? '')
  const [state, setState] = useState<{ isSaving?: boolean; fault?: ReactNode; theirs?: Theirs; isAsking?: boolean }>({})
  const dialog = useDialog(loadConflict)
  const now = { version: task.version, text: task.description }

  const close = (sent?: string) => {
    uploading.stop()
    draft.end(sent)
    setState({})
    requestAnimationFrame(() => document.activeElement === document.body && edit.current?.focus())
  }
  /** Puts the text away. "Undo" brings it back, because it is nowhere else. */
  const discard = (from: { text: string; base: typeof now }, isChanged: boolean) => {
    close()
    if (isChanged) say(<FormattedMessage id="draft.discarded" />, { name: <FormattedMessage id="action.undo" />, run: () => draft.begin(from) })
  }
  const send = async (base = draft.open!.base) => {
    const text = writer.current!.read()
    if (uploading.lines.length) return setState(old => ({ ...old, fault: <FormattedMessage id="file.wait" /> }))
    if (text === base.text) return close()
    setState(old => ({ ...old, isSaving: true, fault: undefined }))
    try {
      // With the version from which the text was made, not with a later one: only so the server notices what others did.
      const send = () => ask('PATCH /workspaces/{workspace_id}/tasks/{id}', { path: { workspace_id: workspace.id, id: task.id }, body: { base_version: base.version, changes: { description: text } } })
      await own(task, {}, send)
      close(text)
      announce(formatMessage({ id: 'description.saved' }))
    } catch (fault) {
      const current = currentOf(fault)
      // Whoever has closed the task hears of it all the same. The text is still there as a draft.
      if (!writer.current) return complain(<FormattedMessage id="description.not_saved" values={{ key: task.key, reason: <Reason fault={fault} changing /> }} />)
      if (!current) return setState(old => ({ ...old, isSaving: false, fault: <Reason fault={fault} changing /> }))
      const events = await client.fetchQuery({ ...queries.history(workspace.id, task.id), staleTime: 0 }).catch(() => [])
      const last = whoChanged(events, 'description')
      setState({ theirs: { task: current, who: words.people.get(last?.actor_id ?? '')?.name, at: last?.at }, isAsking: true })
      void dialog.load()
    }
  }
  const { theirs } = state
  const baseOf = ({ version, description }: TaskBody) => ({ version, text: description })

  return (
    <Part isPage={isPage} name={<FormattedMessage id="description.name" />}>
      {draft.saved && mayEdit && (
        <Saved draft={draft.saved} onContinue={() => draft.begin(draft.saved!)} onDiscard={() => discard({ text: draft.saved!.text, base: draft.saved!.base }, true)} />
      )}
      {!draft.open ? (
        <>
          {task.description && (
            <div className="py-[0.25rem]">
              <Text text={task.description} {...around} />
            </div>
          )}
          {mayEdit && !draft.saved && (
            <button
              ref={edit}
              type="button"
              data-edit-description=""
              className="-ms-2 inline-flex min-h-control-list items-center rounded-control px-2 text-muted print:hidden hover:bg-hover hover:text-ink max-medium:min-h-[2.75rem]"
              onClick={() => draft.begin({ text: task.description, base: now })}
            >
              <FormattedMessage id={task.description ? 'description.edit' : 'description.add'} />
            </button>
          )}
          {!task.description && !mayEdit && (
            <p className="py-[0.375rem] text-muted">
              <FormattedMessage id="task.field.none" />
            </p>
          )}
        </>
      ) : (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
          <Writer
            key={draft.open.key}
            ref={writer}
            label={formatMessage({ id: 'description.name' })}
            start={draft.open.text}
            people={people}
            nameOf={around.nameOf}
            onFiles={mayAttach ? uploading.add : undefined}
            previewOf={file => previewOf(workspace.id, file)}
            onChange={draft.note}
            isSent={state.isSaving}
            onSend={() => void send()}
            onLeave={() => save.current?.focus()}
          />
          <Uploads {...uploading} />
          {theirs && !state.isAsking && (
            <section className="rounded-card bg-hover px-3 py-2" aria-label={formatMessage({ id: 'conflict.theirs.plain' })}>
              <p className="pb-1 text-small text-muted">
                <FormattedMessage id="conflict.theirs" values={{ who: theirs.who ?? <FormattedMessage id="history.somebody" /> }} />
              </p>
              <Text text={theirs.task.description} {...around} />
            </section>
          )}
          <div role="alert" className="*:items-start *:p-0">
            {state.fault && <Wrong>{state.fault}</Wrong>}
          </div>
          <div className="flex flex-wrap gap-2 *:min-h-[2.25rem] max-medium:*:min-h-[2.75rem]">
            <Button ref={save} kind="main" working={state.isSaving} onClick={() => void send()}>
              <FormattedMessage id="action.save" />
            </Button>
            <Button
              onClick={() => {
                const text = writer.current!.read()
                discard({ text, base: draft.open!.base }, text !== draft.open!.base.text)
              }}
            >
              <FormattedMessage id="action.cancel" />
            </Button>
            {mayAttach && <ChooseFiles {...uploading} />}
          </div>
          {/* Below the buttons: it can come while somebody presses one, and must not push it away from the hand. */}
          {task.description !== draft.open.base.text && !theirs && !state.isSaving && (
            <p role="status" className="text-small text-muted">
              <FormattedMessage id="description.changed" />
            </p>
          )}
        </div>
      )}
      {theirs &&
        dialog.show({
          open: !!state.isAsking,
          mine: writer.current?.read() ?? '',
          theirs,
          around,
          onMine: () => {
            draft.rebase(baseOf(theirs.task))
            setState({})
            void send(baseOf(theirs.task))
          },
          onTheirs: () => discard({ text: writer.current!.read(), base: baseOf(theirs.task) }, true),
          onEdit: () => {
            draft.rebase(baseOf(theirs.task))
            setState({ theirs })
          },
        })}
    </Part>
  )
}
