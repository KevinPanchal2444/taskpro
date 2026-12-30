import { useQuery } from '@tanstack/react-query'
import { useRef, useState, type ReactElement } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import type { ProjectBody, TaskItem } from '../../api/gen/types'
import { faceOf } from '../../api/files'
import { queries } from '../../api/queries'
import { useDialog } from '../../api/useDialog'
import { ChoiceMenu, Menu, MenuTick, type Choice } from '../../ui/Menu'
import { Day } from '../../ui/Moment'
import { priorities, PriorityMark } from '../../ui/Priority'
import { Face, SwatchLabel } from '../../ui/small'
import { StatusBox } from '../../ui/StatusBox'
import { addDays, nextMonday, today } from './dates'
import type { Change } from './useChangeTask'
import type { Words } from './useWords'

const loadPickDay = () => import('./PickDay').then(m => m.PickDay)

export type MenuField = 'status_id' | 'priority' | 'assignee_id' | 'label_ids' | 'type_id' | 'start_date' | 'due_date'
type Props = { workspace: string; project: ProjectBody; words: Words; task: TaskItem; onChange: Change; trigger: ReactElement; isOpenAtFirst?: boolean; onClosed?: () => void }

/** The button of a field opens what one can choose there. */
export function FieldMenu({ field, ...props }: Props & { field: MenuField }) {
  if (field === 'assignee_id') return <AssigneeMenu {...props} />
  if (field === 'label_ids') return <LabelMenu {...props} />
  if (field === 'start_date' || field === 'due_date') return <DayMenu field={field} {...props} />
  return <PlainMenu field={field} {...props} />
}

function useName(task: TaskItem, field: MenuField) {
  const { formatMessage } = useIntl()
  return formatMessage({ id: 'task.field.of' }, { key: task.key, field: formatMessage({ id: `task.field.${field}` }) })
}

function PlainMenu({ field, project, words, task, onChange, ...menu }: Omit<Props, 'workspace'> & { field: 'status_id' | 'priority' | 'type_id'; workspace: string }) {
  const name = useName(task, field)
  const { trigger, isOpenAtFirst, onClosed } = menu
  if (field === 'priority') {
    const choices: Choice<number>[] = priorities.map((p, value) => ({ value, text: value ? <PriorityMark priority={value} /> : <FormattedMessage id={`priority.${p}`} /> }))
    return <ChoiceMenu {...{ name, trigger, isOpenAtFirst, onClosed }} choices={choices.toReversed()} chosen={task.priority} onPick={value => void onChange(task, field, value)} />
  }
  const choices: Choice<string>[] =
    field === 'status_id'
      ? project.statuses.map(s => ({
          value: s.id,
          typed: s.name,
          text: (
            <>
              <StatusBox category={s.category} colour={s.color} />
              <span className="min-w-0 wrap-anywhere">{s.name}</span>
            </>
          ),
        }))
      : [...words.types.values()].filter(t => !t.archived_at || t.id === task.type_id).map(t => ({ value: t.id, typed: t.name, text: <SwatchLabel name={t.name} colour={t.color} /> }))
  return <ChoiceMenu {...{ name, trigger, isOpenAtFirst, onClosed }} choices={choices} chosen={task[field]} onPick={value => void onChange(task, field, value)} />
}

/** Everybody who can see the project. shortcut: a plain list, a field to search in it when a workspace has hundreds of people. */
function AssigneeMenu({ workspace, project, task, onChange, trigger, isOpenAtFirst, onClosed }: Props) {
  const name = useName(task, 'assignee_id')
  const { data: people = [], isError } = useQuery(queries.projectPeople(workspace, project.id))
  const choices: Choice<string | null>[] = [
    ...people.map(p => ({
      value: p.id,
      typed: p.name,
      text: (
        <>
          <Face name={p.name} picture={faceOf(workspace, p)} />
          <span className="min-w-0 wrap-anywhere">{p.name}</span>
        </>
      ),
    })),
    { value: null, text: <FormattedMessage id={isError ? 'task.assignee.failed' : 'task.assignee.none'} /> },
  ]
  return <ChoiceMenu {...{ name, trigger, isOpenAtFirst, onClosed }} choices={choices} chosen={task.assignee_id} onPick={value => void onChange(task, 'assignee_id', value)} />
}

function LabelMenu({ words, task, onChange, trigger, isOpenAtFirst, onClosed }: Props) {
  const name = useName(task, 'label_ids')
  const all = [...words.labels.values()]
  return (
    <Menu {...{ name, trigger, isOpenAtFirst, onClosed }}>
      {all.map(l => (
        <MenuTick
          key={l.id}
          typed={l.name}
          isOn={task.label_ids.includes(l.id)}
          onPick={isOn => void onChange(task, 'label_ids', isOn ? [...task.label_ids, l.id] : task.label_ids.filter(id => id !== l.id))}
        >
          <SwatchLabel name={l.name} colour={l.color} />
        </MenuTick>
      ))}
      {!all.length && (
        <p className="p-2 text-muted">
          <FormattedMessage id="labels.none" />
        </p>
      )}
    </Menu>
  )
}

function DayMenu({ field, task, onChange, trigger, isOpenAtFirst, onClosed }: Props & { field: 'start_date' | 'due_date' }) {
  const name = useName(task, field)
  const { formatDate } = useIntl()
  const [isPicking, setPicking] = useState(false)
  const isNext = useRef(false)
  const dialog = useDialog(loadPickDay)
  const now = today()
  const near = { today: now, tomorrow: addDays(now, 1), monday: nextMonday(now), fortnight: addDays(now, 14) }
  const choices: Choice<string | null>[] = [
    ...Object.entries(near).map(([id, value]) => ({
      value,
      text: <FormattedMessage id={`due.${id as keyof typeof near}`} />,
      hint: formatDate(`${value}T12:00`, { weekday: 'short', day: 'numeric', month: 'short' }),
    })),
    { value: 'other', text: <FormattedMessage id="due.other" /> },
    { value: null, text: <FormattedMessage id="due.none" /> },
  ]
  const chosen = task[field]
  if (chosen && !choices.some(c => c.value === chosen)) choices.unshift({ value: chosen, text: <Day day={chosen} /> })
  return (
    <>
      <ChoiceMenu
        {...{ name, trigger, isOpenAtFirst }}
        choices={choices}
        chosen={chosen}
        onPick={value => {
          if (value !== 'other') return void onChange(task, field, value)
          void dialog.load()
          isNext.current = true
        }}
        // Not before the menu is gone, because the dialog gives the focus back to where it was.
        onClosed={() => {
          if (isNext.current) setPicking(true)
          else onClosed?.()
          isNext.current = false
        }}
      />
      {dialog.show({ title: name, open: isPicking, day: chosen, onPick: day => void onChange(task, field, day), onClose: () => (setPicking(false), onClosed?.()) })}
    </>
  )
}
