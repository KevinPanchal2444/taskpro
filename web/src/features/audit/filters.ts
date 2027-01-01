import { addDays, isDay, toDay } from '../tasks'

/** What of the log somebody looks at. It stands in the address, so that the page can be handed on. Days are those of whoever reads. */
export type AuditFilter = { person?: string; kind?: Area; from?: string; to?: string }

/** The first words of the kinds that stand in the log. */
export const areas = ['member', 'role', 'invitation', 'project', 'workspace', 'task', 'token', 'webhook', 'import', 'export'] as const
type Area = (typeof areas)[number]

const day = (value: unknown) => (isDay(value) ? value : undefined)

export const readFilter = (search: Record<string, unknown>): AuditFilter => ({
  person: typeof search.person === 'string' && /^[\da-f-]{36}$/i.test(search.person) ? search.person : undefined,
  kind: areas.find(a => a === search.kind),
  from: day(search.from),
  to: day(search.to),
})

/** The last one that the fields take. */
export const lastDay = '9999-12-31'

const begins = (day: string) => new Date(`${day}T00:00`).toISOString()

/** Both days belong to it, so it ends where the day after the last one begins. */
export const queryOf = ({ person, kind, from, to }: AuditFilter) => ({
  ...(person && { person }),
  ...(kind && { kind }),
  ...(from && { since: begins(from) }),
  ...(to && to < lastDay && { until: begins(addDays(to, 1)) }),
})

/** The day of a moment, where the reader is. */
export const dayOf = (at: string) => toDay(new Date(at))
