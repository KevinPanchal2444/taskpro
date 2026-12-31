import { useQueryClient } from '@tanstack/react-query'
import { ask } from '../../api/ask'
import type { ImportAnswerBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { useMutation } from '@tanstack/react-query'

const configuring = (id: string) => ['import', id]
/** What has the same scope goes to the server one after the other. */
export const scopeOf = (id: string) => ({ id: `import ${id}` })
type Settings = Pick<ImportAnswerBody, 'options' | 'mapping'>

/**
 * Changes how an import is read or what becomes what. It shows at once, and is sent one after the other, each time with
 * everything, because the server completes what is missing: other columns bring other statuses and people.
 */
export function useSettle(workspace_id: string, id: string) {
  const client = useQueryClient()
  const { queryKey } = queries.import(workspace_id, id)
  return useMutation({
    mutationKey: configuring(id),
    scope: scopeOf(id),
    onMutate: async (change: (now: Settings) => Partial<Settings>) => {
      await client.cancelQueries({ queryKey })
      client.setQueryData(queryKey, now => now && { ...now, state: 'draft' as const, problem: null, ...change(now) })
    },
    mutationFn: async () => {
      const { options, mapping } = client.getQueryData(queryKey)!
      return ask('PATCH /workspaces/{workspace_id}/imports/{id}', { path: { workspace_id, id }, body: { options, mapping } })
    },
    // Another change that waits stands on the page already, and the answer to it comes later.
    onSuccess: now => void (client.isMutating({ mutationKey: configuring(id) }) === 1 && client.setQueryData(queryKey, now)),
    onError: () => client.invalidateQueries({ queryKey }),
  }).mutate
}
