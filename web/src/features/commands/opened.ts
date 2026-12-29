import { createStore } from '../../ui/store'

/** The dialog that a key, a button or a command has opened, on any page of a workspace. */
export type Opened = 'task' | 'project' | 'search' | 'keys'
export const opened = createStore<Opened | undefined>(undefined)
export const open = (name?: Opened) => opened.set(() => name)
