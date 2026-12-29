import { useQuery } from '@tanstack/react-query'
import { queries } from '../../api/queries'

const nobody: { id: string; name: string }[] = []

/** Whoever can be mentioned in a project. Until they are loaded, and if that fails, one writes without. */
export const useProjectPeople = (workspace: string, project: string) => useQuery(queries.projectPeople(workspace, project)).data ?? nobody
