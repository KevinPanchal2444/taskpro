import { FormattedMessage } from 'react-intl'
import type { CustomRole, MemberItem, ProjectPersonItem } from '../../api/gen/types'

type Somebody = { role: MemberItem['role'] | ProjectPersonItem['role']; custom_role: CustomRole | null }

/** People by their roles: the fixed ones in their order, and then those of the workspace's own by their names. */
export function parts<P extends Somebody>(roles: readonly P['role'][], people: P[]) {
  const fixed = roles.map(role => ({ key: role as string, name: <FormattedMessage id={`role.${role}`} />, people: people.filter(p => p.role === role && !p.custom_role) }))
  const own = new Map(people.flatMap(({ custom_role: r }) => (r ? [[r.id, r.name] as const] : [])))
  const others = [...own].toSorted(([, a], [, b]) => a.localeCompare(b)).map(([id, name]) => ({ key: id, name: <span className="wrap-anywhere">{name}</span>, people: people.filter(p => p.custom_role?.id === id) }))
  return [...fixed, ...others].filter(p => p.people.length)
}
