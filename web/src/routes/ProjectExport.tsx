import { Exports } from '../features/exports'
import { SettingsHead } from '../features/projects/SettingsHead'
import { Missing } from '../ui/Missing'
import { useProject } from './useProject'

export function ProjectExport() {
  const { workspace, project } = useProject()
  if (!project.permissions.includes('project.export')) return <Missing />
  return (
    <>
      <SettingsHead workspace={workspace} project={project} page="export" />
      <Exports key={project.id} workspace={workspace} project={project} />
    </>
  )
}
