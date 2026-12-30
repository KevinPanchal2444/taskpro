import { useQuery } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import { FormattedMessage, useIntl } from 'react-intl'
import type { WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { Entry, EntryHeading, useNarrow } from '../navigation'
import { entriesOf, useFavourites } from './favourites'

/** The projects in the navigation. If they cannot be loaded, the page with all of them says why. */
export function ProjectEntries({ workspace: { id, slug } }: { workspace: WorkspaceBody }) {
  const { formatMessage } = useIntl()
  const here = useParams({ strict: false }).key?.split('-')[0] // OPS, also of the task OPS-3
  const { data = [] } = useQuery(queries.projects(id))
  const favourites = useFavourites()
  const isNarrow = useNarrow() // The bar at the bottom has room for one entry only.
  const shown = isNarrow ? [] : entriesOf(data, favourites)
  const isHere = here !== undefined && !shown.some(p => p.key === here)
  return (
    <>
      <EntryHeading>
        <FormattedMessage id="projects.title" />
      </EntryHeading>
      {shown.map(p => (
        <Entry key={p.id} icon="folder-simple" letters={p.key.slice(0, 3)} name={p.name} isHere={p.key === here} to="/w/$slug/p/$key" params={{ slug, key: p.key }} />
      ))}
      <Entry icon="folder-simple" name={formatMessage({ id: isNarrow ? 'projects.title' : 'projects.all' })} isHere={isHere} to="/w/$slug/projects" params={{ slug }} />
    </>
  )
}
