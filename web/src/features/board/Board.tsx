import { useNavigate, useParams, useSearch } from '@tanstack/react-router'
import { memo, type MouseEvent, type ReactNode } from 'react'
import { isLate, labels, me, projectOf, projects, statuses, tasks, type StatusId, type Task } from '../../demo/tasks'
import { Glide } from '../../ui/Glide'
import { buttonLooks, plainClass } from '../../ui/Button'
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
  const { project } = useParams({ from: '/w/depot/p/$project' })
  const filters = useSearch({ from: '/w/depot/p/$project' })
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
          className="flex min-h-0 flex-1 gap-3 overflow-x-auto px-3 pb-1 max-medium:snap-x max-medium:snap-mandatory max-medium:scroll-p-4 max-medium:px-4 max-medium:pb-4"
          data-board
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
    <section
      className="flex min-h-0 max-w-[21rem] flex-[1_0_15.75rem] flex-col max-medium:snap-start max-medium:basis-[calc(100vw-3.5rem)]"
      data-status={id}
      aria-label={name}
    >
      <header className="flex items-center gap-2 pt-1 pe-1 pb-2 ps-2">
        <StatusBox category={category} colour={colour} />
        <h2 className="text-interface font-[600] tracking-[0]">{name}</h2>
        <span className="text-muted tabular-nums font-stretch-92%">{children.length}</span>
        <button className={`${plainClass} ms-auto`} onClick={() => openNewTask({ project, status: id })} aria-label={`New task in ${name}`}>
          <Icon name="plus" />
        </button>
      </header>
      <ol className="flex flex-1 flex-col gap-2 overflow-y-auto rounded-card px-[2px] pt-[2px] pb-8 max-medium:pb-[6rem]">{children}</ol>
    </section>
  )
}

// In the hand it is a copy that follows the pointer. The place where it will land carries the highlighter.
// Cards out of sight cost nothing, also while the page changes its width beside an opening task.
const cardClass =
  'relative grid cursor-grab gap-2 rounded-card bg-raised p-3 [contain-intrinsic-size:auto_6rem] [content-visibility:auto] select-none [transition:box-shadow_var(--time-quick),background_var(--time-quick)] [-webkit-touch-callout:none] data-held:pointer-events-none data-held:fixed data-held:z-20 data-held:m-0 data-held:cursor-grabbing data-held:list-none data-held:shadow-held data-held:[content-visibility:visible] data-held:[will-change:transform] data-landing:bg-marker/34 data-landing:shadow-none data-landing:inset-ring-2 data-landing:inset-ring-marker data-landing:*:invisible data-slot:bg-marker/34 data-slot:shadow-none data-slot:inset-ring-2 data-slot:inset-ring-marker data-slot:*:invisible'

// Remembered, because a column may hold hundreds and most of them stay as they are.
const Card = memo(function Card({ task, here, held }: { task: Task; here: boolean; held: boolean }) {
  const status = statuses.find(s => s.id === task.status)!
  const finished = task.subtasks.filter(s => s.done).length
  return (
    <li
      className={`${cardClass} ${here ? 'ring-2 ring-action' : 'shadow-card hover:shadow-lift'}`}
      data-slot={held ? '' : undefined}
      // eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex -- the arrow keys go from card to card, see keys.ts
      tabIndex={0}
      data-card={task.key}
      data-glide={task.key}
      aria-label={`${task.key}, ${task.title}. ${status.name}`}
    >
      <button className="line-clamp-3 cursor-[inherit] font-[500] text-pretty max-medium:text-[1rem] max-medium:leading-[1.375rem]" tabIndex={-1}>
        {task.title}
      </button>
      {task.labels.length > 0 && <Labels names={task.labels} />}
      <div className="relative flex min-h-[1.5rem] flex-wrap items-center gap-x-3 gap-y-1 pe-[2rem] text-small text-muted *:last:absolute *:last:end-0 *:last:bottom-0">
        <span className="tabular-nums font-stretch-92%">{task.key}</span>
        <Due task={task} />
        <PriorityMark priority={task.priority} />
        {task.comments.length > 0 && (
          <span className="inline-flex items-center gap-1 whitespace-nowrap">
            <Icon name="chat-circle" className="text-[0.9375rem]" />
            {task.comments.length}
            <span className="sr-only">comments</span>
          </span>
        )}
        {task.subtasks.length > 0 && (
          <span className="inline-flex items-center gap-1 whitespace-nowrap">
            <Icon name="list-checks" className="text-[0.9375rem]" />
            {finished}/{task.subtasks.length}
            <span className="sr-only">subtasks done</span>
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
    <button className={active ? buttonLooks.set : buttonLooks.normal}>
      {name}: {value}
      <Down />
    </button>
  )
  const { assignee, label, due } = filters
  return (
    <div
      className="flex basis-full flex-wrap gap-2 max-medium:-mx-4 max-medium:flex-nowrap max-medium:overflow-x-auto max-medium:px-4 max-medium:py-[2px] max-medium:*:min-h-[2.5rem] max-medium:*:shrink-0"
      role="group"
      aria-label="Filter"
    >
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
        <button className={buttonLooks.normal} onClick={() => set({ assignee: undefined, label: undefined, due: undefined })}>
          Clear filters
        </button>
      )}
    </div>
  )
}
