import '../i18n/work'
import { useIntl } from 'react-intl'
import { Head } from '../features/account'
import { NewTaskButton } from '../features/commands'
import { Search as All } from '../features/search/Search'
import { useWorkspace } from './useWorkspace'

export function Search() {
  const { formatMessage } = useIntl()
  const workspace = useWorkspace()
  return (
    <>
      <Head title={formatMessage({ id: 'navigation.search' })}>
        <NewTaskButton />
      </Head>
      <All key={workspace.id} workspace={workspace} />
    </>
  )
}
