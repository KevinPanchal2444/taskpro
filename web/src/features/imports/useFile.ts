import { useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { ask } from '../../api/ask'
import { queries } from '../../api/queries'
import { useChange } from '../../api/useChange'
import { suggestKey } from '../projects'

/** Sends the file of an import. The first one also gets a project to go into, named after it. */
export function useFile(workspace_id: string) {
  const client = useQueryClient()
  const [part, setPart] = useState<number>()
  const send = useChange({
    mutationFn: async ({ id, file }: { id: string; file: File }) => {
      const path = { workspace_id, id }
      await ask('PUT /workspaces/{workspace_id}/imports/{id}/content', { path, body: file, onProgress: setPart })
      const now = await ask('GET /workspaces/{workspace_id}/imports/{id}', { path })
      if (now.source === 'taskpro') return now // it knows the names of its projects
      const [into] = now.mapping.projects ?? []
      if (into?.id || into?.name) return now
      const name = file.name.replace(/\.\w+$/, '').replace(/[_\s]+/g, ' ').trim().slice(0, 120) || file.name.slice(0, 120)
      const taken = (await client.ensureQueryData(queries.projects(workspace_id))).map(p => p.key)
      const mapping = { ...now.mapping, projects: [{ from: '', name, key: suggestKey(name, taken) }] }
      return ask('PATCH /workspaces/{workspace_id}/imports/{id}', { path, body: { options: now.options, mapping } })
    },
    onSuccess: now => {
      client.setQueryData(queries.import(workspace_id, now.id).queryKey, now)
      void client.invalidateQueries({ queryKey: queries.imports(workspace_id).queryKey, exact: true })
    },
    onSettled: () => setPart(undefined),
  })
  return { ...send, part }
}
