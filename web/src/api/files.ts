import type { FileItem } from './gen/types'

const inWorkspace = (workspace: string) => `/api/v1/workspaces/${workspace}`

export const contentOf = (workspace: string, file: string) => `${inWorkspace(workspace)}/files/${file}/content`
export const exportOf = (workspace: string, id: string) => `${inWorkspace(workspace)}/exports/${id}/content`
export const previewOf = (workspace: string, file: string) => `${inWorkspace(workspace)}/files/${file}/thumbnail`

/** The picture of a person, if there is one. The server shows it only to those who share the workspace. */
export const faceOf = (workspace?: string, person?: { id: string; avatar: string | null }) =>
  workspace && person?.avatar ? `${inWorkspace(workspace)}/people/${person.id}/avatar?v=${encodeURIComponent(person.avatar)}` : undefined

/** What the server lets a browser show. */
export const isPicture = (file: Pick<FileItem, 'content_type'>) => /^image\/(png|jpeg|gif|webp)$/.test(file.content_type)

/** The id in the address of a file as texts hold it, such as `![A lamp](file:0198…)`. Nothing else may become a part of an address. */
export const fileIn = (address: unknown) => (typeof address === 'string' ? /^file:([0-9a-f-]{36})$/.exec(address)?.[1] : undefined)
