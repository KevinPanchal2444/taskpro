import { Picture } from './Picture'

const lamp = `data:image/svg+xml,${encodeURIComponent('<svg xmlns="http://www.w3.org/2000/svg" width="240" height="160"><circle cx="120" cy="80" r="60"/></svg>')}`

export default { title: 'Picture', component: Picture }
export const Shown = { args: { address: lamp, alt: 'A lamp' } }
/** The name stands there, and the picture is asked for a few times more. */
export const NotThere = { args: { address: 'data:image/png;base64,broken', alt: 'A lamp' } }
