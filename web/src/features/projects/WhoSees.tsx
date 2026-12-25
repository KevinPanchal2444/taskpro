import { useQuery, useSuspenseQuery } from '@tanstack/react-query'
import { FormattedMessage, useIntl } from 'react-intl'
import type { ProjectBody, WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'

/** Who can see the project now, in a sentence or two. Guests are named, because they are from outside. */
export function WhoSees({ workspace, project }: { workspace: WorkspaceBody; project: ProjectBody }) {
  const { formatList } = useIntl()
  const { data: people } = useSuspenseQuery(queries.projectPeople(workspace.id, project.id))
  const { data: members = [] } = useQuery({ ...queries.members(workspace.id), enabled: workspace.permissions.includes('members.read') })
  const guests = people.filter(p => members.some(m => m.id === p.id && m.role === 'guest')).map(p => p.name)
  return (
    <>
      {project.visibility === 'private' ? (
        <FormattedMessage id="project.seen.private" values={{ count: people.length }} />
      ) : (
        <FormattedMessage id={`project.seen.${project.default_role}`} values={{ workspace: workspace.name }} />
      )}
      {guests.length > 0 && (
        <>
          {' '}
          <FormattedMessage id="project.seen.guests" values={{ count: guests.length, names: formatList(guests.toSorted()) }} />
        </>
      )}
    </>
  )
}
