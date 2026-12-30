import { useQuery } from '@tanstack/react-query'
import { useMemo } from 'react'
import { faceOf } from '../../api/files'
import { queries } from '../../api/queries'
import type { Person } from '../../editor/Writer'

const nobody: Person[] = []

/** Whoever can be mentioned in a project. Until they are loaded, and if that fails, one writes without. */
export function useProjectPeople(workspace: string, project: string) {
  const { data } = useQuery(queries.projectPeople(workspace, project))
  return useMemo(() => data?.map((p): Person => ({ id: p.id, name: p.name, picture: faceOf(workspace, p) })) ?? nobody, [data, workspace])
}
