import '../i18n/projects'
import '../i18n/work'
import { useSuspenseQuery } from '@tanstack/react-query'
import { useRouteContext } from '@tanstack/react-router'
import { queries } from '../api/queries'
import { isGone } from '../api/request'
import { useWorkspace } from './useWorkspace'

/** The project whose page is open, with its workspace. Whoever loses it while the page is open sees it no longer. */
export function useProject() {
  const workspace = useWorkspace()
  const { projectId } = useRouteContext({ from: '/w/$slug/p/$key' })
  const { data: project, error } = useSuspenseQuery(queries.project(workspace.id, projectId))
  if (isGone(error)) throw error
  return { workspace, project }
}
