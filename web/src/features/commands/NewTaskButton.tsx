import { FormattedMessage } from 'react-intl'
import { HeadButton } from '../navigation'
import { open } from './opened'

/** At the head of the pages with tasks. Everywhere else the key C does the same. */
export const NewTaskButton = () => (
  <HeadButton icon="plus" aria-keyshortcuts="c" onClick={() => open('task')}>
    <FormattedMessage id="task.new" />
  </HeadButton>
)
