import '../i18n/people'
import '../i18n/projects'
import '../i18n/work'
import { FormattedMessage } from 'react-intl'
import { Area } from '../api/Area'
import { Projects as All } from '../features/projects/Projects'
import { SavedViews } from '../features/views'
import { useWorkspace } from './useWorkspace'

export function Projects() {
  const workspace = useWorkspace()
  return (
    <>
      <All key={workspace.id} workspace={workspace} />
      <Area failed={<FormattedMessage id="view.failed" />} loading={null}>
        <SavedViews workspace={workspace} />
      </Area>
    </>
  )
}
