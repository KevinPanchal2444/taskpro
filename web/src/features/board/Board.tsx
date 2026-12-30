import { useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { Link, useNavigate, useSearch } from '@tanstack/react-router'
import { useEffect, useLayoutEffect, useMemo, useRef, useState, type MouseEvent, type ReactNode } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import type { ProjectBody, WorkspaceBody } from '../../api/gen/types'
import { liveOf } from '../../api/live/live'
import { queries } from '../../api/queries'
import { useDialog } from '../../api/useDialog'
import { Button, plainClass } from '../../ui/Button'
import { Empty } from '../../ui/Empty'
import { Glide, withoutGliding } from '../../ui/Glide'
import { Icon } from '../../ui/Icon'
import { StatusBox } from '../../ui/StatusBox'
import { useNarrow } from '../navigation'
import { isFinished, loadMoveTask, useMove, useWords } from '../tasks'
import { AddLine } from './AddLine'
import { Card } from './Card'
import { askBoard, columnsOf, recentDays, withPlace, type Column, type Place } from './columns'
import { boardKeys, cardOf, targetOf } from './keys'
import { useDrag } from './useDrag'

/** The tasks of a project, one column for each status. */
export function Board({ workspace: { id: workspace }, project }: { workspace: WorkspaceBody; project: ProjectBody }) {
  const { finished, filter, task: open } = useSearch({ from: '/w/$slug/p/$key/' })
  const navigate = useNavigate()
  const client = useQueryClient()
  const isNarrow = useNarrow()
  const asked = useMemo(() => askBoard(project.id, finished === 'all', filter), [project.id, finished, filter])
  const { data } = useSuspenseQuery(queries.tasks(workspace, asked))
  const words = useWords(workspace, project.id)
  const move = useMove(workspace, project, asked)
  const columns = useMemo(() => columnsOf(project.statuses, data), [project.statuses, data])
  const [tab, setTab] = useState(project.statuses[0]!.id)
  const [stop, setStop] = useState<string>()
  const [adding, setAdding] = useState<string>()
  const [asking, setAsking] = useState<{ id: string; open: boolean }>()
  const dialog = useDialog(loadMoveTask)
  const [mayEdit, mayCreate] = [project.permissions.includes('tasks.edit'), project.permissions.includes('tasks.create')]

  /** The card that a key has moved is drawn somewhere else, and gets the focus there. */
  const focused = useRef<string>(undefined)
  useLayoutEffect(() => {
    const card = focused.current && cardOf(focused.current)
    if (card && document.activeElement !== card) card.focus()
  })
  /** As it is at this moment. The next key can come before the last one has been drawn. */
  const now = () => columnsOf(project.statuses, client.getQueryData(queries.tasks(workspace, asked).queryKey) ?? data)
  const taskOf = (id: string) => columns.flatMap(c => c.items).find(t => t.id === id)
  const go = (place: Place) => {
    const task = now().flatMap(c => c.items).find(t => t.id === place.id)
    if (task) void move(task, targetOf(now(), place))
  }
  const moveWithKey = (place: Place) => {
    focused.current = place.id
    setTimeout(() => (focused.current = undefined), 300)
    if (isNarrow) setTab(place.status)
    withoutGliding(() => go(place))
  }
  const { place, onPointerDown, onClickCapture } = useDrag(columns, mayEdit ? go : undefined)
  const show = (id: string) => void navigate({ to: '.', search: old => ({ ...old, task: taskOf(id)?.key }) })
  const askWhere = (id: string) => {
    setAsking({ id, open: true })
    void dialog.load()
  }
  const onClick = (e: MouseEvent) => {
    const target = e.target as Element
    const asks = target.closest<HTMLElement>('[data-move]')?.dataset.move
    const id = target.closest<HTMLElement>('[data-card]')?.dataset.card
    if (asks) askWhere(asks)
    else if (id) show(id)
  }

  const shown = withPlace(columns, place)
  // One card of each column can be reached with the tab key, and from there the others with the arrows.
  const isStop = (c: Column, id: string) => (c.items.some(t => t.id === stop) ? stop : c.items[0]?.id) === id
  const moving = asking && taskOf(asking.id)
  const isEmpty = !adding && !shown.some(c => c.total)
  return (
    <>
      {isNarrow && <Tabs columns={shown} chosen={tab} onChoose={setTab} onAdd={mayCreate ? setAdding : undefined} />}
      <Glide key={project.id}>
        <div
          className="flex min-h-0 flex-1 gap-3 overflow-x-auto px-3 pb-1 max-medium:px-4 max-medium:pb-4"
          data-board
          role="presentation"
          onPointerDown={onPointerDown}
          onClickCapture={onClickCapture}
          onClick={onClick}
          onFocus={e => setStop(old => (e.target as HTMLElement).dataset.card ?? old)}
          onContextMenu={e => place && e.preventDefault()}
          onKeyDown={e => boardKeys(e, now(), { onOpen: show, ...(mayEdit && { onMove: moveWithKey, onAsk: askWhere }) })}
        >
          {shown
            .filter(c => !isNarrow || c.status.id === tab)
            .map((c, at) => (
              <ColumnPart
                key={c.status.id}
                column={c}
                isAlone={isNarrow}
                onAdd={mayCreate ? () => setAdding(c.status.id) : undefined}
                below={
                  <>
                    {isEmpty && at === 0 && (
                      <Empty text={<FormattedMessage id={filter ? 'list.no_match' : 'board.empty'} />}>
                        {!filter && mayCreate && (
                          <Button onClick={() => setAdding(c.status.id)}>
                            <FormattedMessage id="task.create" />
                          </Button>
                        )}
                      </Empty>
                    )}
                    <Below column={c} isAll={finished === 'all'} onMore={() => liveOf(client, workspace).more(asked, c.status.id)} />
                    {adding === c.status.id && (
                      <AddLine workspace={workspace} project={project} status={c.status} onClose={() => setAdding(undefined)} />
                    )}
                  </>
                }
              >
                {c.items.map(t => (
                  <Card
                    key={t.id}
                    task={t}
                    status={c.status}
                    words={words}
                    isOpen={open === t.key}
                    isHeld={place?.id === t.id}
                    isStop={isStop(c, t.id)}
                    mayMove={mayEdit}
                  />
                ))}
              </ColumnPart>
            ))}
        </div>
      </Glide>
      {moving &&
        dialog.show({ project, board: data, task: moving, open: asking.open, onClose: () => setAsking({ ...asking, open: false }), onMove: target => void move(moving, target) })}
    </>
  )
}

const inView = { block: 'nearest', inline: 'nearest' } as const

type TabsProps = { columns: Column[]; chosen: string; onChoose: (status: string) => void; onAdd?: (status: string) => void }

/** On narrow screens one column has the whole width, and these are the heads of all. */
function Tabs({ columns, chosen, onChoose, onAdd }: TabsProps) {
  const { formatMessage } = useIntl()
  const row = useRef<HTMLDivElement>(null)
  // A card that a key moves takes its column along.
  useEffect(() => {
    row.current?.querySelector('[aria-pressed=true]')?.scrollIntoView(inView)
  }, [chosen])
  const here = columns.find(c => c.status.id === chosen)
  return (
    <div className="flex shrink-0 items-center pe-3 pb-2">
      <div
        ref={row}
        onFocus={e => e.target.scrollIntoView(inView)}
        className="flex min-w-0 flex-1 scroll-px-4 gap-2 overflow-x-auto px-4 py-1"
        role="group"
        aria-label={formatMessage({ id: 'board.columns' })}
      >
        {columns.map(({ status, total }) => (
          <button
            key={status.id}
            type="button"
            className="flex min-h-[2.5rem] max-w-[14rem] shrink-0 items-center gap-2 rounded-control px-3 font-[500] text-muted aria-pressed:bg-ink/8 aria-pressed:text-ink"
            aria-pressed={status.id === chosen}
            onClick={() => onChoose(status.id)}
          >
            <StatusBox category={status.category} colour={status.color} />
            <span className="truncate" title={status.name}>
              {status.name}
            </span>
            <span className="tabular-nums font-stretch-92%">{total}</span>
          </button>
        ))}
      </div>
      {here && onAdd && <AddButton status={here.status.name} onClick={() => onAdd(chosen)} />}
    </div>
  )
}

function AddButton({ status, onClick }: { status: string; onClick: () => void }) {
  const name = useIntl().formatMessage({ id: 'task.new.in' }, { status })
  return (
    <button type="button" className={`${plainClass} ms-auto shrink-0 max-medium:size-[2.75rem]`} onClick={onClick} aria-label={name}>
      <Icon name="plus" />
    </button>
  )
}

type PartProps = { column: Column; /** The tabs say its name already. */ isAlone: boolean; onAdd?: () => void; below: ReactNode; children: ReactNode[] }

function ColumnPart({ column: { status, total }, isAlone, onAdd, below, children }: PartProps) {
  return (
    <section className="flex min-h-0 max-w-[21rem] flex-[1_0_15.75rem] flex-col max-medium:max-w-none max-medium:min-w-0 max-medium:flex-1" data-column={status.id} aria-label={status.name}>
      <header className={isAlone ? 'sr-only' : 'flex items-center gap-2 pt-1 pe-1 pb-2 ps-2'}>
        <StatusBox category={status.category} colour={status.color} />
        <h2 className="min-w-0 truncate text-interface font-[600] tracking-[0]" title={status.name}>
          {status.name}
        </h2>
        <span className="text-muted tabular-nums font-stretch-92%">{total}</span>
        {onAdd && !isAlone && <AddButton status={status.name} onClick={onAdd} />}
      </header>
      <div className="flex flex-1 flex-col gap-2 overflow-y-auto rounded-card px-[2px] pt-[2px] pb-8 max-medium:pb-[6rem]">
        <ol className="flex flex-col gap-2">{children}</ol>
        {below}
      </div>
    </section>
  )
}

/** What a column does not show yet: the next cards, and what was finished longer ago. */
function Below({ column: { status, items, total, next }, isAll, onMore }: { column: Column; isAll: boolean; onMore: () => Promise<void> }) {
  const [isLoading, setLoading] = useState(false)
  const more = () => {
    setLoading(true)
    void onMore()
      .catch(() => undefined) // The button stays, and the bar at the top says that the server does not answer.
      .finally(() => setLoading(false))
  }
  return (
    <>
      {next && (
        <Button working={isLoading} onClick={more}>
          <FormattedMessage id="board.more" values={{ count: Math.min(100, total - items.length) }} />
        </Button>
      )}
      {isFinished(status.category) && (
        <p className="px-2 text-small text-muted">
          {!isAll && <FormattedMessage id="board.recent" values={{ days: recentDays }} />}{' '}
          <Link to="." search={old => ({ ...old, finished: isAll ? undefined : 'all' })} className="text-link">
            <FormattedMessage id={isAll ? 'board.finished.recent' : 'board.finished.all'} values={{ days: recentDays }} />
          </Link>
        </p>
      )}
    </>
  )
}
