import '../i18n/work'
import { useSuspenseQuery } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import { queries } from '../api/queries'
import { Task } from '../features/task/Task'
import { usePageTitle } from '../ui/usePageTitle'
import { useWorkspace } from './useWorkspace'

/** The task whose key stands in the address. */
export function OpenTask({ taskKey, isPage = false }: { taskKey: string; isPage?: boolean }) {
  const workspace = useWorkspace()
  const { data: id } = useSuspenseQuery(queries.taskByKey(workspace.id, taskKey))
  return <Task key={id} workspace={workspace} id={id} isPage={isPage} />
}

export function TaskPage() {
  const { key } = useParams({ from: '/w/$slug/t/$key' })
  usePageTitle(key)
  return (
    <div className="flex h-full flex-col max-medium:h-[calc(100%+5.5rem)]">
      <OpenTask taskKey={key} isPage />
    </div>
  )
}
