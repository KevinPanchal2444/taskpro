import { addDays, toDay } from './dates'

/** The day of a moment, where the reader is. */
export const dayOf = (at: string) => toDay(new Date(at))

/** The last one that the fields take. */
export const lastDay = '9999-12-31'

const begins = (day: string) => new Date(`${day}T00:00`).toISOString()

/** What the server is asked for. Both days belong to it, so it ends where the day after the last one begins. */
export const spanOf = (from?: string, to?: string) => ({ ...(from && { since: begins(from) }), ...(to && to < lastDay && { until: begins(addDays(to, 1)) }) })
