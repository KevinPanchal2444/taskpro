import { useSearch } from '@tanstack/react-router'
import { useMemo } from 'react'
import { Audit, readFilter } from '../features/audit'
import { SettingsHead } from '../features/workspaces'
import { Missing } from '../ui/Missing'
import { useWorkspace } from './useWorkspace'

export function WorkspaceAudit() {
  const workspace = useWorkspace()
  const search = useSearch({ from: '/w/$slug/settings/audit' })
  const filter = useMemo(() => readFilter(search), [search])
  if (!workspace.permissions.includes('audit.read')) return <Missing />
  return (
    <>
      <SettingsHead workspace={workspace} />
      <Audit key={workspace.id} workspace={workspace} filter={filter} />
    </>
  )
}
