import { useQuery, useSuspenseQueries } from '@tanstack/react-query'
import { useMemo } from 'react'
import { faceOf } from '../../api/files'
import { queries } from '../../api/queries'

const byId = <T extends { id: string }>(all: T[]) => new Map(all.map(one => [one.id, one]))

/**
 * What the ids in a task stand for: people, labels and types of the workspace. With a project, only who can see it counts as
 * active, because somebody who has lost it still has tasks there.
 */
export function useWords(workspace: string, project?: string) {
  const [people, labels, types] = useSuspenseQueries({ queries: [queries.people(workspace), queries.labels(workspace), queries.taskTypes(workspace)] })
  const { data: here } = useQuery({ ...queries.projectPeople(workspace, project ?? ''), enabled: !!project })
  return useMemo(() => {
    const may = here && new Set(here.map(p => p.id))
    return {
      people: byId(people.data.map(p => ({ ...p, picture: faceOf(workspace, p), active: p.active && (!may || may.has(p.id)) }))),
      labels: byId(labels.data),
      types: byId(types.data),
    }
  }, [workspace, people.data, here, labels.data, types.data])
}
export type Words = ReturnType<typeof useWords>
