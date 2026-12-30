import type { Sought } from '../../api/queries'

// A number in the address arrives as one.
const text = (value: unknown) => (typeof value === 'string' || typeof value === 'number' ? String(value) || undefined : undefined)
/** What the address of the search says. What makes no sense stays, and the server says so. Without it one would see more tasks than the sender of the link. */
export const readSought = ({ q, project, status, person }: Record<string, unknown>): Sought => ({ q: text(q), project: text(project), status: text(status), person: text(person) })
