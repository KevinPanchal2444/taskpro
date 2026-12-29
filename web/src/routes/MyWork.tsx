import '../i18n/work'
import { FormattedMessage, useIntl } from 'react-intl'
import { Area } from '../api/Area'
import { Head } from '../features/account'
import { NewTaskButton } from '../features/commands'
import { MyWork as Tasks } from '../features/work'
import { useWorkspace } from './useWorkspace'

/** The first page of a workspace. */
export function MyWork() {
  const { formatMessage } = useIntl()
  const workspace = useWorkspace()
  return (
    <>
      <Head title={formatMessage({ id: 'navigation.work' })}>
        <NewTaskButton />
      </Head>
      <Area failed={<FormattedMessage id="tasks.failed" />}>
        <Tasks key={workspace.id} workspace={workspace} />
      </Area>
    </>
  )
}
