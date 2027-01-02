import type { PartState } from '../../api/gen/types'

/** What can be wrong with each part, besides that its state cannot be found out. */
export const problems = {
  database: [],
  mail: ['none', 'failing'],
  storage: ['full', 'low'],
  jobs: ['late', 'failed'],
  backup: ['not_yet', 'none', 'future', 'old', 'untried', 'missing'],
  certificate: ['none', 'not_yet', 'ended', 'other_name', 'soon'],
} as const satisfies Record<PartState['what'], readonly PartState['problem'][]>

type Name = { [What in keyof typeof problems]: `${What}.${(typeof problems)[What][number]}` }[keyof typeof problems] | 'unreadable'

/** The names of the two texts: what is the case, and what it means and what to do. */
export function problemOf(what: PartState['what'], problem: PartState['problem']) {
  const isKnown = (problems[what] as readonly string[]).includes(problem)
  const name = (isKnown ? `${what}.${problem}` : 'unreadable') as Name
  return { title: `admin.state.${name}`, advice: `admin.state.${name}.do` } as const
}
