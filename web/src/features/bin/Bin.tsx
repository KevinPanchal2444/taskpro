import { useSuspenseQuery } from '@tanstack/react-query'
import { FormattedMessage, useIntl } from 'react-intl'
import type { BinItem, ProjectBody, WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { Button } from '../../ui/Button'
import { Empty } from '../../ui/Empty'
import { Day } from '../../ui/Moment'
import { MarginPart, rowWidthClass } from '../../ui/small'
import { toDay, useRestore, useToday, useWords } from '../tasks'

/** The tasks that were deleted in the last 30 days, the last ones first. */
export function Bin({ workspace, project }: { workspace: WorkspaceBody; project: ProjectBody }) {
  const { data } = useSuspenseQuery(queries.bin(workspace.id, project.id))
  const { people } = useWords(workspace.id)
  useToday() // "Today" in the margin becomes "Yesterday" at midnight.
  if (!data.length)
    return (
      <MarginPart margin={null} as="div">
        <Empty text={<FormattedMessage id="bin.empty" />} />
      </MarginPart>
    )
  const dayOf = (t: BinItem) => toDay(new Date(t.deleted_at!))
  const days = [...new Set(data.map(dayOf))].map(day => [day, data.filter(t => dayOf(t) === day)] as const)
  return days.map(([day, tasks]) => (
    <MarginPart key={day} margin={<Day day={day} />}>
      {tasks.map(t => (
        <Row key={t.id} workspace={workspace.id} task={t} by={people.get(t.deleted_by ?? '')?.name} mayRestore={project.permissions.includes('tasks.delete')} />
      ))}
    </MarginPart>
  ))
}

function Row({ workspace, task: { id, key, title }, by, mayRestore }: { workspace: string; task: BinItem; by?: string; mayRestore: boolean }) {
  const { formatMessage } = useIntl()
  const restore = useRestore(workspace, id)
  return (
    <li className={`${rowWidthClass} flex min-h-[3rem] items-center gap-3 rounded-control px-2 hover:bg-hover max-medium:rounded-none max-medium:px-4 max-medium:py-1`} data-person-row>
      <span className="flex min-w-0 flex-1 items-center gap-x-4 max-medium:flex-col max-medium:items-start">
        <span className="min-w-0 flex-1 max-medium:wrap-anywhere medium:truncate" title={title}>
          {title}
        </span>
        <span className="max-w-1/2 text-muted max-medium:max-w-full max-medium:text-small max-medium:wrap-anywhere medium:truncate">
          <span className="tabular-nums font-stretch-92%">{key}</span>
          {by && <> · {by}</>}
        </span>
      </span>
      {mayRestore && (
        <Button aria-label={formatMessage({ id: 'bin.restore' }, { key })} working={restore.isPending || restore.isSuccess} onClick={() => restore.mutate()}>
          <FormattedMessage id="task.restore" />
        </Button>
      )}
    </li>
  )
}
