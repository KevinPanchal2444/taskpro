import { useQuery } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import { FormattedMessage, useIntl } from 'react-intl'
import type { WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { Entry, EntryHeading, useNarrow } from '../navigation'

const mostEntries = 8

/** Saved views in the navigation. The others, and on narrow screens all of them, stand on the page with the projects. */
export function ViewEntries({ workspace: { id, slug } }: { workspace: WorkspaceBody }) {
  const { formatMessage } = useIntl()
  const here = useParams({ strict: false }).id
  const { data = [] } = useQuery(queries.views(id))
  if (useNarrow() || !data.length) return null
  const shown = data.slice(0, mostEntries)
  const isMore = data.length > mostEntries
  const open = isMore && data.slice(mostEntries).find(v => v.id === here)
  return (
    <>
      <EntryHeading>
        <FormattedMessage id="navigation.views" />
      </EntryHeading>
      {[...shown, ...(open ? [open] : [])].map(v => (
        <Entry key={v.id} icon="funnel" name={v.name} to="/w/$slug/views/$id" params={{ slug, id: v.id }} />
      ))}
      {isMore && <Entry icon="funnel" name={formatMessage({ id: 'navigation.views.all' })} to="/w/$slug/projects" params={{ slug }} />}
    </>
  )
}
