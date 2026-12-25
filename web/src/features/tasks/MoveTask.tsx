import { FormattedMessage, useIntl } from 'react-intl'
import { fieldOf, Form, useFields } from '../../api/Form'
import type { ProjectBody, TaskItem } from '../../api/gen/types'
import type { Tasks } from '../../api/live/lists'
import { Dialog } from '../../ui/Dialog'
import { SelectField } from '../../ui/fields'
import type { Target } from './useMove'

type Props = { project: ProjectBody; board: Tasks; task: TaskItem; open: boolean; onClose: () => void; onMove: (target: Target) => void }

/** The way to move a task without dragging and without knowing the keys. */
export function MoveTask({ task, open, onClose, ...rest }: Props) {
  const back = () => document.querySelector<HTMLElement>(`[data-card="${task.id}"]`) ?? document.querySelector<HTMLElement>('main')
  return (
    <Dialog title={<FormattedMessage id="task.move.title" values={{ key: task.key }} />} open={open} onClose={onClose} returnTo={back}>
      <Fields task={task} onClose={onClose} {...rest} />
    </Dialog>
  )
}

function Fields({ project, board, task, onClose, onMove }: Omit<Props, 'open'>) {
  const { formatMessage } = useIntl()
  const form = useFields({ status: task.status_id, place: 'end' })
  const status = form.watch('status')
  const others = (board.sections.find(s => s.status === status)?.items ?? []).filter(t => t.id !== task.id)
  const forStatus = fieldOf(form, 'status')
  const send = ({ place }: { place: string }) => {
    const at = others.findIndex(t => t.id === place)
    onClose()
    onMove({ status, ...(place === 'top' ? { below: others[0] } : at >= 0 && { above: others[at], below: others[at + 1] }) })
    return Promise.resolve()
  }
  return (
    <Form form={form} onSend={send} onCancel={onClose} action={<FormattedMessage id="task.move" />}>
      <SelectField
        label={formatMessage({ id: 'field.status' })}
        {...forStatus}
        onChange={e => {
          void forStatus.onChange(e)
          form.setValue('place', 'end') // the tasks to choose from are others now
        }}
      >
        {project.statuses.map(s => (
          <option key={s.id} value={s.id}>
            {s.name}
          </option>
        ))}
      </SelectField>
      <SelectField label={formatMessage({ id: 'task.move.place' })} {...fieldOf(form, 'place')}>
        <option value="top">{formatMessage({ id: 'task.move.top' })}</option>
        <option value="end">{formatMessage({ id: 'task.move.end' })}</option>
        {others.map(({ id, key, title }) => (
          <option key={id} value={id}>
            {formatMessage({ id: 'task.move.after' }, { key, title })}
          </option>
        ))}
      </SelectField>
    </Form>
  )
}
