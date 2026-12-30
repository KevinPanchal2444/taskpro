import { FormattedMessage } from 'react-intl'
import { Area } from '../api/Area'
import { Board } from '../features/board/Board'
import { askBoard } from '../features/board/columns'
import { useShown } from '../features/tasks'
import type { PageOf } from './View'

export function ViewBoard({ workspace, project, bar }: PageOf) {
  const { finished, filter } = useShown().shown
  return (
    <>
      {bar(askBoard(project!.id, finished === 'all', filter))}
      <Area failed={<FormattedMessage id="tasks.failed" />}>
        <Board workspace={workspace} project={project!} />
      </Area>
    </>
  )
}
