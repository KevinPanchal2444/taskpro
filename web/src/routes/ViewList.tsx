import { FormattedMessage } from 'react-intl'
import { Area } from '../api/Area'
import { askList } from '../features/list/columns'
import { List } from '../features/list/List'
import { useShown } from '../features/tasks'
import type { PageOf } from './View'

export function ViewList({ bar, ...rest }: PageOf) {
  const { shown } = useShown()
  return (
    <>
      {bar(askList(rest.project?.id, shown))}
      <Area failed={<FormattedMessage id="tasks.failed" />}>
        <List {...rest} />
      </Area>
    </>
  )
}
