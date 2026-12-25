import { useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { useNavigate, useSearch } from '@tanstack/react-router'
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type FocusEvent, type KeyboardEvent, type MouseEvent } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import type { ProjectBody, Sort, TaskItem, WorkspaceBody } from '../../api/gen/types'
import { liveOf } from '../../api/live/live'
import { queries } from '../../api/queries'
import { Button } from '../../ui/Button'
import { Empty } from '../../ui/Empty'
import { Icon } from '../../ui/Icon'
import { Menu, MenuTick } from '../../ui/Menu'
import { useNarrow } from '../navigation'
import { readSort, sortBy, useChangeTask, useWords } from '../tasks'
import { allColumns, askList, factsOf, readColumns, writeColumns, type Column } from './columns'
import { Row, type Editing } from './Row'
import { useRows } from './useRows'

/** So many rows before the end the next ones are asked for. */
const ahead = 60
const most = 1000

/** The tasks of a project as a table. Arrow keys go from cell to cell, Enter changes a value or opens the task. */
export function List({ workspace: { id: workspace }, project }: { workspace: WorkspaceBody; project: ProjectBody }) {
  const { filter, sort: sortText, columns: columnText, task: open } = useSearch({ from: '/w/$slug/p/$key/' })
  const asked = useMemo(() => askList(project.id, { filter, sort: sortText }), [project.id, filter, sortText])
  const { data } = useSuspenseQuery(queries.tasks(workspace, asked))
  const { items, next, total = 0 } = data.sections[0]!
  const words = useWords(workspace)
  const change = useChangeTask(workspace, project, words)
  const isNarrow = useNarrow()
  const shown = useMemo<Column[]>(() => (isNarrow ? ['title'] : readColumns(columnText)), [isNarrow, columnText])
  const template = shown.map(c => factsOf(c).width).join(' ')
  const { box, height, reach, page, from, to } = useRows(items.length, isNarrow ? 4 : 2.5)
  const mayEdit = project.permissions.includes('tasks.edit')
  // One function for all rows, although it is made anew with every drawing.
  const latest = useRef(change)
  useLayoutEffect(() => void (latest.current = change))
  const onChange = useCallback<typeof change>((...args) => latest.current(...args), [])
  const [editing, setEditing] = useState<Editing>()

  useEffect(() => {
    // eslint-disable-next-line react-hooks/set-state-in-effect -- it has been drawn, and that is what counts
    if (editing?.isNew) setEditing({ ...editing, isNew: false })
  }, [editing])

  const more = useMore(workspace, asked, !!next && to > items.length - ahead)
  const cell = useCell(items, shown, box, reach, page)

  const onClick = (e: MouseEvent) => {
    const button = (e.target as Element).closest<HTMLElement>('button[data-cell]')
    const id = button?.closest<HTMLElement>('[data-row]')?.dataset.row
    const column = button?.dataset.cell as Column
    if (id && !(editing?.id === id && editing.column === column)) setEditing({ id, column, isNew: true })
  }

  if (!items.length && !next) return <Nothing isFiltered={!!filter} />
  const drawn = items.slice(from, to).map((task, i) => ({ task, at: from + i }))
  // The row with the focus stays, also when it is scrolled away. Otherwise the keys would begin at the top again.
  if (cell.row >= 0 && (cell.row < from || cell.row >= to)) drawn.push({ task: items[cell.row]!, at: cell.row })
  return (
    <div className="mx-3 mb-3 flex min-h-0 flex-1 flex-col max-medium:mx-0 max-medium:mb-0">
      <div className="flex min-h-control-list items-center px-2 pb-1 text-muted max-medium:px-4">
        <FormattedMessage id={total > most ? 'list.count.more' : 'list.count'} values={{ count: Math.min(total, most) }} />
        {!isNarrow && (
          <span className="ms-auto">
            <ColumnMenu shown={shown} />
          </span>
        )}
      </div>
      <div
        ref={box}
        role="grid"
        tabIndex={-1}
        aria-label={project.name}
        aria-rowcount={total > most || next ? (total > most ? -1 : total + 1) : items.length + 1}
        className="relative min-h-0 flex-1 overflow-auto rounded-card bg-sheet shadow-card max-medium:rounded-none max-medium:pb-[5.5rem] max-medium:shadow-none"
        onKeyDown={cell.onKeyDown}
        onFocus={cell.onFocus}
        onClick={onClick}
      >
        <Head shown={shown} template={template} sort={readSort(sortText)} stop={cell.row < 0 ? cell.column : undefined} isNarrow={isNarrow} />
        <div role="rowgroup" className="relative min-w-fit" style={{ height: items.length * height }}>
          {drawn.map(({ task, at }) => (
            <Row
              key={task.id}
              {...{ workspace, project, words, task, template, height, isNarrow, mayEdit, onChange }}
              columns={shown}
              number={at + 2}
              top={at * height}
              stop={cell.row === at ? cell.column : undefined}
              editing={editing?.id === task.id ? editing : undefined}
              isOpen={open === task.key}
            />
          ))}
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
    if (!target.dataset.cell || e.altKey || e.metaKey || e.shiftKey) return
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
  const navigate = useNavigate()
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
                  onClick={e => void navigate({ to: '.', search: old => ({ ...old, sort: sortBy(by, sort, e.shiftKey) }), replace: true })}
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

function ColumnMenu({ shown }: { shown: Column[] }) {
  const navigate = useNavigate()
  const { formatMessage } = useIntl()
  const pick = (column: Column, isOn: boolean) =>
    void navigate({ to: '.', search: old => ({ ...old, columns: writeColumns(isOn ? [...shown, column] : shown.filter(c => c !== column)) }), replace: true })
  return (
    <Menu
      name={formatMessage({ id: 'list.columns' })}
      align="end"
      trigger={
        <Button>
          <FormattedMessage id="list.columns" />
        </Button>
      }
    >
      {allColumns
        .filter(c => c !== 'title')
        .map(c => (
          <MenuTick key={c} isOn={shown.includes(c)} onPick={isOn => pick(c, isOn)}>
            <FormattedMessage id={`list.column.${c}`} />
          </MenuTick>
        ))}
    </Menu>
  )
}

function Nothing({ isFiltered }: { isFiltered: boolean }) {
  const navigate = useNavigate()
  return (
    <div className="px-3">
      <Empty text={<FormattedMessage id={isFiltered ? 'list.no_match' : 'list.empty'} />}>
        {isFiltered && (
          <Button onClick={() => void navigate({ to: '.', search: old => ({ ...old, filter: undefined }) })}>
            <FormattedMessage id="filter.clear" />
          </Button>
        )}
      </Empty>
    </div>
  )
}
