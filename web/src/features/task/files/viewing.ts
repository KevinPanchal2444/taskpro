import { createStore } from '../../../ui/store'

/** The picture that is shown large. The list of files opens it, and so do the pictures in texts. */
export const viewing = createStore({ task: '', id: '', name: '', isOpen: false })
export const view = (task: string, { id, name }: { id: string; name: string }) => viewing.set(() => ({ task, id, name, isOpen: true }))
