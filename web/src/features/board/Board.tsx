import { useNavigate, useParams, useSearch } from '@tanstack/react-router'
import { memo, type MouseEvent, type ReactNode } from 'react'
import { isLate, labels, me, projectOf, projects, statuses, tasks, type StatusId, type Task } from '../../demo/tasks'
import { Glide } from '../../ui/Glide'
import { Icon } from '../../ui/Icon'
import { ChoiceMenu } from '../../ui/Menu'
import { Face, PriorityMark, SwatchLabel } from '../../ui/small'
import { StatusBox } from '../../ui/StatusBox'
import { PageHead } from '../navigation'
import { daysBetween, Down, Due, Labels, NewTaskButton, openNewTask, personChoices, today, useOpenTask } from '../tasks'
import { boardKeys } from './keys'
import { useDrag } from './useDrag'

export type Filters = { assignee?: string; label?: string; due?: 'late' | 'week' }

const fits = (t: Task, by: Filters) =>
  (!by.assignee || t.assignee === by.assignee) &&
  (!by.label || t.labels.includes(by.label)) &&
  (!by.due || (by.due === 'late' ? isLate(t) : t.due !== null && daysBetween(today(), t.due) >= 0 && daysBetween(today(), t.due) <= 7))

export function Board() {
  const { project } = useParams({ from: '/w/$slug/p/$project' })
  const filters = useSearch({ from: '/w/$slug/p/$project' })
  const { open, show } = useOpenTask()
  const shown = tasks.use().filter(t => projectOf(t) === project && fits(t, filters))
  const { place, onPointerDown, onClickCapture } = useDrag(shown)

  const openCard = (e: MouseEvent) => {
    const key = (e.target as Element).closest<HTMLElement>('[data-card]')?.dataset.card
    if (key) show(key)
  }

  return (
    <>
      <PageHead title={projects[project]!} person={me}>
        <NewTaskButton project={project} />
        <FilterBar filters={filters} />
      </PageHead>
      <Glide key={project}>
        <div
          className="board"
          role="presentation"
          onPointerDown={onPointerDown}
          onClickCapture={onClickCapture}
          onClick={openCard}
          onContextMenu={e => place && e.preventDefault()}
          onKeyDown={e => boardKeys(e, shown, show)}
        >
          {statuses.map(s => (
            <Column key={s.id} id={s.id} project={project}>
              {inColumn(shown, s.id, place).map(t => (
                <Card key={t.key} task={t} here={open === t.key} held={place?.key === t.key} />
              ))}
            </Column>
          ))}
        </div>
      </Glide>
    </>
  )
}

/** The cards of a column, with the dragged one where it would land. */
function inColumn(shown: Task[], status: StatusId, place: { key: string; status: StatusId; before?: string } | null) {
  if (!place) return shown.filter(t => t.status === status)
  const held = shown.find(t => t.key === place.key)
  const column = shown.filter(t => t.status === status && t !== held)
  if (!held || place.status !== status) return column
  const at = column.findIndex(t => t.key === place.before)
  return column.toSpliced(at < 0 ? column.length : at, 0, held)
}

function Column({ id, project, children }: { id: StatusId; project: string; children: ReactNode[] }) {
  const { name, category, colour } = statuses.find(s => s.id === id)!
  return (
    <section className="column" data-status={id} aria-label={name}>
      <header>
        <StatusBox category={category} colour={colour} />
        <h2>{name}</h2>
        <span className="num muted">{children.length}</span>
        <button className="plain" onClick={() => openNewTask({ project, status: id })} aria-label={`New task in ${name}`}>
          <Icon name="plus" />
        </button>
      </header>
      <ol>{children}</ol>
    </section>
  )
}

// Remembered, because a column may hold hundreds and most of them stay as they are.
const Card = memo(function Card({ task, here, held }: { task: Task; here: boolean; held: boolean }) {
  const status = statuses.find(s => s.id === task.status)!
  const finished = task.subtasks.filter(s => s.done).length
  return (
    <li
      className={`card ${here ? 'here' : ''} ${held ? 'slot' : ''}`}
      // eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex -- the arrow keys go from card to card, see keys.ts
      tabIndex={0}
      data-card={task.key}
      data-glide={task.key}
      aria-label={`${task.key}, ${task.title}. ${status.name}`}
    >
      <button tabIndex={-1}>{task.title}</button>
      {task.labels.length > 0 && <Labels names={task.labels} />}
      <div className="foot">
        <span className="num">{task.key}</span>
        <Due task={task} />
        <PriorityMark priority={task.priority} />
        {task.comments.length > 0 && (
          <span className="with-icon">
            <Icon name="chat-circle" />
            {task.comments.length}
            <span className="hidden-text">comments</span>
          </span>
        )}
        {task.subtasks.length > 0 && (
          <span className="with-icon">
            <Icon name="list-checks" />
            {finished}/{task.subtasks.length}
            <span className="hidden-text">subtasks done</span>
          </span>
        )}
        <Face name={task.assignee} label={`Assigned to ${task.assignee}`} />
      </div>
    </li>
  )
})

function FilterBar({ filters }: { filters: Filters }) {
  const navigate = useNavigate()
  const set = (change: Filters) => void navigate({ to: '.', search: old => ({ ...old, ...change }) })
  const button = (name: string, value: string, active: boolean) => (
    <button className={`button ${active ? 'set' : ''}`}>
      {name}: {value}
      <Down />
    </button>
  )
  const { assignee, label, due } = filters
  return (
    <div className="filters" role="group" aria-label="Filter">
      <ChoiceMenu
        name="Assignee"
        trigger={button('Assignee', assignee ?? 'anybody', !!assignee)}
        chosen={assignee}
        onPick={value => set({ assignee: value })}
        choices={[{ value: undefined, text: 'Anybody' }, ...personChoices]}
      />
      <ChoiceMenu
        name="Label"
        trigger={button('Label', label ?? 'any', !!label)}
        chosen={label}
        onPick={value => set({ label: value })}
        choices={[
          { value: undefined, text: 'Any label' },
          ...Object.entries(labels).map(([value, colour]) => ({ value, text: <SwatchLabel name={value} colour={colour} /> })),
        ]}
      />
      <ChoiceMenu<Filters['due']>
        name="Due"
        trigger={button('Due', due === 'late' ? 'overdue' : due === 'week' ? 'this week' : 'any time', !!due)}
        chosen={due}
        onPick={value => set({ due: value })}
        choices={[
          { value: undefined, text: 'Any time' },
          { value: 'late', text: 'Overdue' },
          { value: 'week', text: 'This week' },
        ]}
      />
      {(assignee || label || due) && (
        <button className="button" onClick={() => set({ assignee: undefined, label: undefined, due: undefined })}>
          Clear filters
        </button>
      )}
    </div>
  )
}
