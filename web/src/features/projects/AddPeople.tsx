import { useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import { fieldOf, Form, useFields } from '../../api/Form'
import type { ProjectBody, WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { useChange } from '../../api/useChange'
import { Button, endsClass } from '../../ui/Button'
import { Dialog } from '../../ui/Dialog'
import { SelectField, TextField, TickBox, Wrong } from '../../ui/fields'
import { say } from '../../ui/messages'
import { byName } from './favourites'
import { projectRoles, type ProjectRole } from './rights'

type Props = { workspace: WorkspaceBody; project: ProjectBody; open: boolean; onClose: () => void }

export function AddPeople({ open, onClose, ...rest }: Props) {
  return (
    <Dialog title={<FormattedMessage id="project.people.add" />} open={open} onClose={onClose}>
      <Fields onClose={onClose} {...rest} />
    </Dialog>
  )
}

/** From so many on there is a field to find somebody. */
const manyPeople = 8

function Fields({ workspace, project, onClose }: Omit<Props, 'open'>) {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const { data: members } = useSuspenseQuery(queries.members(workspace.id))
  const { data: people } = useSuspenseQuery(queries.projectPeople(workspace.id, project.id))
  const others = byName(members.filter(m => !people.some(p => p.id === m.id && p.own_role)))
  const [chosen, setChosen] = useState<string[]>([])
  const [sought, setSought] = useState('')
  const [isMissing, setMissing] = useState(false)
  const form = useFields<{ role: ProjectRole }>({ role: 'contributor' })
  const add = useChange({
    mutationFn: async (role: ProjectRole) => {
      // One after the other. If one fails the others are in already, and are no longer offered.
      for (const { id } of others.filter(m => chosen.includes(m.id)))
        await ask('PUT /workspaces/{workspace_id}/projects/{id}/members/{user_id}', { path: { workspace_id: workspace.id, id: project.id, user_id: id }, body: { role } })
    },
    onSuccess: () => {
      onClose()
      say(<FormattedMessage id="project.people.added" values={{ count: chosen.length, name: others.find(m => m.id === chosen[0])?.name }} />)
    },
    onSettled: () => client.invalidateQueries({ queryKey: queries.workspace(workspace.id).queryKey }),
  })
  if (!others.length)
    return (
      <>
        <p className="mt-3">
          <FormattedMessage id="project.people.all" />
        </p>
        <div className={endsClass}>
          <Button onClick={onClose}>
            <FormattedMessage id="action.close" />
          </Button>
        </div>
      </>
    )
  const send = async ({ role }: { role: ProjectRole }) => {
    setMissing(!chosen.length)
    if (chosen.length) await add.mutateAsync(role)
    else document.querySelector<HTMLElement>('[data-people] input')?.focus()
  }
  const fits = (text: string) => text.toLocaleLowerCase().includes(sought.trim().toLocaleLowerCase())
  const toggle = (id: string) => {
    setMissing(false)
    setChosen(all => (all.includes(id) ? all.filter(other => other !== id) : [...all, id]))
  }
  const role = form.watch('role')
  return (
    <Form form={form} onSend={send} onCancel={onClose} action={<FormattedMessage id="project.people.add" />}>
      {others.length >= manyPeople && <TextField label={formatMessage({ id: 'project.people.find' })} type="search" autoComplete="off" value={sought} onChange={e => setSought(e.target.value)} />}
      <fieldset className="mt-4 min-w-0 border-0 p-0" data-people>
        <legend className="font-[500]">
          <FormattedMessage id="project.people.who" />
        </legend>
        <div className="max-h-[14rem] overflow-auto ps-1">
          {others
            .filter(m => chosen.includes(m.id) || fits(m.name) || fits(m.email))
            .map(m => (
              <TickBox key={m.id} label={m.name} help={m.email} checked={chosen.includes(m.id)} onChange={() => toggle(m.id)} />
            ))}
        </div>
        <div className="*:px-0 *:pt-2 *:pb-0" aria-live="polite">
          {isMissing && (
            <Wrong>
              <FormattedMessage id="project.people.missing" />
            </Wrong>
          )}
        </div>
      </fieldset>
      <SelectField label={formatMessage({ id: 'field.role' })} help={formatMessage({ id: `role.${role}.may` })} {...fieldOf(form, 'role')}>
        {projectRoles.map(r => (
          <option key={r} value={r}>
            {formatMessage({ id: `role.${r}` })}
          </option>
        ))}
      </SelectField>
    </Form>
  )
}
