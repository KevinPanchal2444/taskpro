import { createStore } from '../../ui/store'

/** The dialog that a key, a button or a command has opened, on any page of a workspace. */
export type Opened = 'task' | 'project' | 'search' | 'keys'
export const opened = createStore<Opened | undefined>(undefined)
export const open = (name?: Opened) => opened.set(() => name)

/** What the form for a new task begins with, if a line for titles has opened it. */
export type Begun = { project: string; title: string; status_id?: string; parent?: { id: string; key: string } }
export const begun = createStore<Begun | undefined>(undefined)
export function openNewTask(from: Begun) {
  begun.set(() => from)
  open('task')
}
