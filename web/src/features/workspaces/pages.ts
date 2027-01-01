import type { WorkspaceBody } from '../../api/gen/types'

/** The pages of the settings, each with the permissions of which one is enough to open it. Every page loads this list, so it is short. */
const needs = {
  general: ['workspace.manage'],
  roles: ['roles.manage'],
  types: ['types.manage'],
  fields: ['fields.manage'],
  webhooks: ['webhooks.manage'],
  import: ['imports.run'],
  export: ['workspace.export', 'audit.read'],
  audit: ['audit.read'],
}
export type SettingsPage = keyof typeof needs

/** A role of the workspace's own can open any of them without the others. */
export const settingsFor = ({ permissions }: Pick<WorkspaceBody, 'permissions'>) => (Object.keys(needs) as SettingsPage[]).filter(page => needs[page].some(n => permissions.includes(n)))
