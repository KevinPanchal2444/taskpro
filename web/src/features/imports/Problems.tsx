import { useSuspenseInfiniteQuery } from '@tanstack/react-query'
import { FormattedMessage, useIntl } from 'react-intl'
import { Area } from '../../api/Area'
import type { ImportAnswerBody, ImportProblem } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { Button } from '../../ui/Button'

const known = [
  'after_due', 'broken', 'changed_here', 'cut', 'deleted_here', 'gone', 'incomplete', 'markup', 'moved_here', 'no_access', 'no_account', 'no_date', 'no_field', 'no_parent', 'no_such_task', 'no_title', 'not_now',
  'not_sent', 'parent_loop', 'restricted', 'restricted_comment', 'service_comments', 'several_people', 'too_deep', 'too_large', 'too_many_comments', 'too_many_labels', 'twice', 'unknown', 'wrong_value',
] as const
/** Parts of a task that have a word here. Every other name is that of an extra field, as the file calls it. */
const parts = ['assignee', 'author', 'comments', 'completed', 'created', 'description', 'due', 'files', 'labels', 'links', 'parent', 'start', 'status', 'title', 'type', 'updated'] as const

type Props = { workspace: string; data: ImportAnswerBody }

export const Problems = (props: Props) => (
  <Area failed={<FormattedMessage id="import.problems.failed" />}>
    <Shown {...props} />
  </Area>
)

/** What does not come over as it is, with the line of the file. */
function Shown({ workspace, data: { id, finished_at } }: Props) {
  const { data, hasNextPage, fetchNextPage, isFetchingNextPage } = useSuspenseInfiniteQuery(queries.importProblems(workspace, id, finished_at))
  const all = data.pages.flatMap(p => p.items)
  if (!all.length) return null
  return (
    <section className="max-w-[48rem] px-2 pb-4 max-medium:px-4" data-problems>
      <h2 className="pb-2 font-[600]">
        <FormattedMessage id="import.problems" />
      </h2>
      <ul className="grid gap-2">
        {all.map((p, at) => (
          <li key={at} className="grid wrap-anywhere">
            <span className="text-small text-muted">
              {p.line ? <FormattedMessage id="import.problem.line" values={{ line: p.line }} /> : null}
              {p.line && p.name ? ' · ' : ''}
              {p.name}
            </span>
            <Said {...p} />
          </li>
        ))}
      </ul>
      {hasNextPage && (
        <div className="pt-3">
          <Button working={isFetchingNextPage} onClick={() => void fetchNextPage()}>
            <FormattedMessage id="import.problems.more" />
          </Button>
        </div>
      )}
    </section>
  )
}

function Said({ code, field = '', value = '', left_out }: ImportProblem) {
  const { formatMessage } = useIntl()
  const part = parts.find(p => p === field)
  const name = part ? formatMessage({ id: `import.column.${part}` }) : field
  return (
    <span>
      <FormattedMessage id={`import.problem.${known.find(k => k === code) ?? 'other'}`} values={{ field: name, value }} />
      {left_out && (
        <>
          {' '}
          <strong className="font-[600]">
            <FormattedMessage id="import.problem.left_out" />
          </strong>
        </>
      )}
    </span>
  )
}
