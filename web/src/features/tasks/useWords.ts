import { useSuspenseQueries } from '@tanstack/react-query'
import { useMemo } from 'react'
import { queries } from '../../api/queries'

const byId = <T extends { id: string }>(all: T[]) => new Map(all.map(one => [one.id, one]))

/** What the ids in a task stand for: people, labels and types of the workspace. */
export function useWords(workspace: string) {
  const [people, labels, types] = useSuspenseQueries({ queries: [queries.people(workspace), queries.labels(workspace), queries.taskTypes(workspace)] })
  return useMemo(() => ({ people: byId(people.data), labels: byId(labels.data), types: byId(types.data) }), [people.data, labels.data, types.data])
}
export type Words = ReturnType<typeof useWords>
