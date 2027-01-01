import { FormattedMessage } from 'react-intl'
import type { ReactNode } from 'react'
import { groupsOf, onlyOwners, type Known } from './permissions'

/** What one may do, as sentences in groups. `note` says something about one of them. */
export function Can({ scope, permissions, note }: { scope: 'workspace' | 'project'; permissions: readonly string[]; note?: (one: string) => ReactNode }) {
  const shown: [string, readonly Known[]][] = groupsOf(scope).map(([group, some]) => [group, group === 'itself' ? [...some, ...onlyOwners] : some])
  return (
    <div className="grid gap-3 py-2">
      {shown
        .map(([group, some]) => ({ group: group as (typeof shown)[number][0] & ReturnType<typeof groupsOf>[number][0], some: some.filter(p => permissions.includes(p)) }))
        .filter(({ some }) => some.length)
        .map(({ group, some }) => (
          <div key={group}>
            <h3 className="text-small font-[600] text-muted">
              <FormattedMessage id={`roles.group.${group}`} />
            </h3>
            <ul>
              {some.map(p => (
                <li key={p} className="py-[0.125rem] wrap-anywhere">
                  <FormattedMessage id={`roles.can.${p}`} />
                  {note && <span className="block text-small text-muted">{note(p)}</span>}
                </li>
              ))}
            </ul>
          </div>
        ))}
    </div>
  )
}

const known = [...groupsOf('workspace'), ...groupsOf('project')].flatMap(([, some]): readonly Known[] => some).concat(onlyOwners)

/** One permission as a sentence. One that a later server knows and this page does not keeps its name. */
export function Permission({ name }: { name: string }) {
  const one = known.find(p => p === name)
  return one ? <FormattedMessage id={`roles.can.${one}`} /> : name
}
