import type { ProjectBody, TaskItem, UsedField } from '../../api/gen/types'

/** An extra field as filters, columns, orders and the history call it. */
export type ExtraName = `custom:${string}`
export const extraName = (id: string): ExtraName => `custom:${id}`
export const isExtra = (name: string): name is ExtraName => /^custom:[\da-f-]{36}$/.test(name)

/** Those that the project shows, in its order. */
export const extrasOf = (project?: Pick<ProjectBody, 'fields'>): UsedField[] => project?.fields.filter(f => !f.archived_at) ?? []
export const extraOf = (project: Pick<ProjectBody, 'fields'> | undefined, name: string) => project?.fields.find(f => extraName(f.id) === name)
/** New tasks need these. */
export const neededOf = (project?: Pick<ProjectBody, 'fields'>) => extrasOf(project).filter(f => f.required)
export const canSort = ({ kind }: UsedField) => kind === 'number' || kind === 'date' || kind === 'select'

/** Without a value it is null, never undefined. */
export const extraValue = (task: Pick<TaskItem, 'custom'>, name: ExtraName) => task.custom[name.slice(7)] ?? null
export const withExtra = ({ custom }: Pick<TaskItem, 'custom'>, name: ExtraName, value: unknown) => {
  const id = name.slice(7)
  return value === null ? Object.fromEntries(Object.entries(custom).filter(([other]) => other !== id)) : { ...custom, [id]: value }
}
