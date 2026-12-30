import { useQueries, useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type ComponentProps, type FocusEvent, type KeyboardEvent } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import type { ProjectBody, Sort, TaskItem, WorkspaceBody } from '../../api/gen/types'
import { liveOf } from '../../api/live/live'
import { queries } from '../../api/queries'
import { Button } from '../../ui/Button'
import { Empty } from '../../ui/Empty'
import { Icon } from '../../ui/Icon'
import { Loading } from '../../ui/Loading'
import { opens } from '../../ui/opens'
import { singleKeys } from '../../ui/singleKeys'
import { useNarrow } from '../navigation'
import { readSort, sortBy, useChangeTask, useShown, useWords, type Change } from '../tasks'
import { askList, factsOf, readColumns, type Column } from './columns'
import { Row } from './Row'
import { useRows } from './useRows'

const ColumnMenu = opens(() => import('./ColumnMenu').then(m => m.ColumnMenu))

/** So many rows before the end the next ones are asked for. */
const ahead = 60
const most = 1000

type Props = { workspace: WorkspaceBody; /** Without one the tasks come from every project. */ project?: ProjectBody; /** What the table is called. */ name: string }

/** Tasks as a table. Arrow keys go from cell to cell, Enter changes a value or opens the task. */
export function List({ workspace: { id: workspace }, project, name }: Props) {
  const { filter, sort: sortText, columns: columnText, task: open } = useShown().shown
  const asked = useMemo(() => askList(project?.id, { filter, sort: sortText }), [project?.id, filter, sortText])
  const { data } = useSuspenseQuery(queries.tasks(workspace, asked))
  const { items, next, total = 0 } = data.sections[0]!
  const words = useWords(workspace, project?.id)
  const projects = useProjects(workspace, project, items)
  const isNarrow = useNarrow()
  const shown = useMemo<Column[]>(() => (isNarrow ? ['title'] : readColumns(columnText)), [isNarrow, columnText])
  const template = shown.map(c => factsOf(c).width).join(' ')
  const { box, height, reach, page, from, to } = useRows(items.length, isNarrow ? 4 : 2.5)

  const more = useMore(workspace, asked, !!next && to > items.length - ahead)
  const cell = useCell(items, shown, box, reach, page)

  if (!items.length && !next) return <Nothing isFiltered={!!filter} />
  if (items.length && !projects.size) return <Loading />
  const drawn = items.slice(from, to).map((task, i) => ({ task, at: from + i }))
  // The row with the focus stays, also when it is scrolled away. Otherwise the keys would begin at the top again.
  if (cell.row >= 0 && (cell.row < from || cell.row >= to)) drawn.push({ task: items[cell.row]!, at: cell.row })
  return (
    <div className="mx-3 mb-3 flex min-h-0 flex-1 flex-col max-medium:mx-0 max-medium:mb-0">
      <div className="flex min-h-control-list items-center px-2 pb-1 text-muted max-medium:px-4">
        <FormattedMessage id={total > most ? 'list.count.more' : 'list.count'} values={{ count: Math.min(total, most) }} />
        {!isNarrow && (
          <span className="ms-auto">
            <ColumnMenu
              shown={shown}
              trigger={
                <Button>
                  <FormattedMessage id="list.columns" />
                </Button>
              }
            />
          </span>
        )}
      </div>
      <div
        ref={box}
        role="grid"
        tabIndex={-1}
        aria-label={name}
        aria-rowcount={total > most || next ? (total > most ? -1 : total + 1) : items.length + 1}
        className="relative min-h-0 flex-1 overflow-auto rounded-card bg-sheet shadow-card max-medium:rounded-none max-medium:pb-[5.5rem] max-medium:shadow-none"
        onKeyDown={cell.onKeyDown}
        onFocus={cell.onFocus}
      >
        <Head shown={shown} template={template} sort={readSort(sortText)} stop={cell.row < 0 ? cell.column : undefined} isNarrow={isNarrow} />
        <div role="rowgroup" className="relative min-w-fit" style={{ height: items.length * height }}>
          {drawn.map(({ task, at }) => {
            const of = projects.get(task.project_id)
            return (
              // One whose project is not there yet comes a moment later.
              of && (
                <RowOf
                  key={task.id}
                  {...{ workspace, words, task, template, height, isNarrow }}
                  project={of}
                  columns={shown}
                  number={at + 2}
                  top={at * height}
                  stop={cell.row === at ? cell.column : undefined}
                  isOpen={open === task.key}
                />
              )
            )
          })}
        </div>
      </div>
      {more.isFailed && (
        <div role="alert" className="flex items-center gap-3 px-2 pt-2">
          <FormattedMessage id="list.more.failed" />
          <Button onClick={more.again}>
            <FormattedMessage id="action.try_again" />
          </Button>
        </div>
      )}
    </div>
  )
}

/** The projects of the tasks, with their statuses and what one may do there. */
function useProjects(workspace: string, project: ProjectBody | undefined, items: TaskItem[]) {
  const ids = useMemo(() => (project ? [] : [...new Set(items.map(t => t.project_id))]), [project, items])
  const loaded = useQueries({ queries: ids.map(id => queries.project(workspace, id)), combine: all => all.flatMap(({ data }) => data ?? []) })
  return useMemo(() => new Map((project ? [project] : loaded).map(p => [p.id, p])), [project, loaded])
}

function RowOf(props: Omit<ComponentProps<typeof Row>, 'mayEdit' | 'onChange'>) {
  const change = useChangeTask(props.workspace, props.project, props.words)
  // The same function every time, although it is made anew with every drawing, so that the row can stay as it is.
  const latest = useRef(change)
  useLayoutEffect(() => void (latest.current = change))
  const onChange = useCallback<Change>((...args) => latest.current(...args), [])
  return <Row {...props} mayEdit={props.project.permissions.includes('tasks.edit')} onChange={onChange} />
}

/** The next hundred comes before one has scrolled to the end. */
function useMore(workspace: string, asked: ReturnType<typeof askList>, isNear: boolean) {
  const client = useQueryClient()
  const [state, setState] = useState<'' | 'loading' | 'failed'>('')
  useEffect(() => {
    if (!isNear || state) return
    // eslint-disable-next-line react-hooks/set-state-in-effect -- it says that the question is on its way
    setState('loading')
    liveOf(client, workspace)
      .more(asked)
      .then(
        () => setState(''),
        () => setState('failed'),
      )
  }, [isNear, state, client, workspace, asked])
  return { isFailed: state === 'failed', again: () => setState('') }
}

/** The cell that the tab key comes to. Row -1 is the head. */
function useCell(items: TaskItem[], shown: Column[], box: React.RefObject<HTMLDivElement | null>, reach: (row: number) => void, page: number) {
  const [at, setAt] = useState<{ id: string | null; row: number; column: Column }>({ id: items[0]?.id ?? null, row: 0, column: 'title' })
  const isMoving = useRef(false)
  const found = at.id === null ? -1 : items.findIndex(t => t.id === at.id)
  // Its task has left the list: the one that stands there now takes its place.
  const row = at.id !== null && found < 0 ? Math.min(at.row, items.length - 1) : found
  if (row !== at.row) setAt({ ...at, row })
  const column = shown.includes(at.column) ? at.column : 'title'

  useLayoutEffect(() => {
    const isLost = at.id !== null && found < 0 && document.activeElement === document.body
    if (!isMoving.current && !isLost) return
    isMoving.current = false
    const place = row < 0 ? '[data-head]' : `[data-row="${items[row]?.id}"]`
    box.current?.querySelector<HTMLElement>(`${place} [data-cell="${column}"]`)?.focus({ preventScroll: true })
  })

  const go = (toRow: number, toColumn: Column) => {
    const next = Math.max(-1, Math.min(items.length - 1, toRow))
    if (next >= 0) reach(next)
    isMoving.current = true
    setAt({ id: next < 0 ? null : items[next]!.id, row: next, column: toColumn })
  }
  const onKeyDown = (e: KeyboardEvent) => {
    const target = e.target as HTMLElement
    if (!target.dataset.cell || e.altKey || e.metaKey || e.shiftKey || (/^[jk]$/.test(e.key) && !singleKeys.get())) return
    const place = shown.indexOf(column)
    const side = (step: number) => shown[Math.max(0, Math.min(shown.length - 1, place + step))]!
    const ways: Record<string, () => void> = e.ctrlKey
      ? { Home: () => go(0, shown[0]!), End: () => go(items.length - 1, shown.at(-1)!) }
      : {
          ArrowDown: () => go(row + 1, column),
          j: () => go(row + 1, column),
          ArrowUp: () => go(row - 1, column),
          k: () => go(row - 1, column),
          ArrowRight: () => go(row, side(1)),
          ArrowLeft: () => go(row, side(-1)),
          Home: () => go(row, shown[0]!),
          End: () => go(row, shown.at(-1)!),
          PageDown: () => go(row + page, column),
          PageUp: () => go(Math.max(0, row - page), column),
        }
    if (!Object.hasOwn(ways, e.key)) return
    e.preventDefault() // also the menu of a button, which the arrow down would open
    ways[e.key]!()
  }
  const onFocus = (e: FocusEvent) => {
    const { cell } = (e.target as HTMLElement).dataset
    if (!cell) return
    const id = e.target.closest<HTMLElement>('[data-row]')?.dataset.row ?? null
    if (id !== at.id || cell !== at.column) setAt({ id, row: items.findIndex(t => t.id === id), column: cell as Column })
  }
  return { row, column, onKeyDown, onFocus }
}

const headCellClass = 'flex h-full w-full min-w-0 items-center gap-1 rounded-control px-2 font-[500] text-muted'

function Head({ shown, template, sort, stop, isNarrow }: { shown: Column[]; template: string; sort: Sort[]; stop?: Column; isNarrow: boolean }) {
  const { show } = useShown()
  const { formatMessage } = useIntl()
  return (
    <div role="rowgroup" data-head className={isNarrow ? 'sr-only' : 'sticky top-0 z-1 min-w-fit bg-sheet'}>
      <div role="row" aria-rowindex={1} className="grid h-[2.5rem] items-center gap-x-2 border-be border-line-strong px-3" style={{ gridTemplateColumns: template }}>
        {shown.map(column => {
          const name = formatMessage({ id: `list.column.${column}` })
          const by = factsOf(column).sort
          const level = sort.findIndex(s => s.field === by)
          const way = sort[level]?.direction
          const at = { 'data-cell': column, tabIndex: stop === column ? 0 : -1 }
          return (
            <div key={column} role="columnheader" aria-sort={by && level === 0 ? (way === 'asc' ? 'ascending' : 'descending') : undefined} className="h-full min-w-0 py-[2px]">
              {by ? (
                <button
                  type="button"
                  className={`${headCellClass} [transition:background_var(--time-quick)] hover:bg-hover ${way ? 'text-ink' : ''}`}
                  title={formatMessage({ id: 'list.sort.help' })}
                  onClick={e => show({ sort: sortBy(by, sort, e.shiftKey) })}
                  {...at}
                >
                  <span className="truncate">{name}</span>
                  {way && <Icon name={way === 'asc' ? 'arrow-up' : 'arrow-down'} className="text-[0.875rem]" />}
                  {way && sort.length > 1 && <span className="text-small tabular-nums">{level + 1}</span>}
                </button>
              ) : (
                <div className={headCellClass} {...at}>
                  <span className="truncate">{name}</span>
                </div>
              )}
            </div>
          )
        })}
      </div>
    </div>
  )
}

function Nothing({ isFiltered }: { isFiltered: boolean }) {
  const { show } = useShown()
  return (
    <div className="px-3">
      <Empty text={<FormattedMessage id={isFiltered ? 'list.no_match' : 'list.empty'} />}>
        {isFiltered && (
          <Button onClick={() => show({ filter: undefined }, false)}>
            <FormattedMessage id="filter.clear" />
          </Button>
        )}
      </Empty>
    </div>
  )
}
