import { FormattedList, FormattedMessage } from 'react-intl'
import type { AuditEntry } from '../../api/gen/types'
import { Permission } from '../roles'
import type { Given, Sentence } from './sentences'

/** A sentence with the names of who, whom and where. */
export function Says({ sentence: { id, values, roles = {}, permissions }, entry: { actor, person, project } }: { sentence: Sentence; entry: AuditEntry }) {
  const who = (one: AuditEntry['actor'], nobody: 'audit.server' | 'audit.somebody') => <strong className="font-[550]">{one?.name ?? <FormattedMessage id={one ? 'audit.somebody' : nobody} />}</strong>
  return (
    <FormattedMessage
      id={id}
      values={{
        ...values,
        ...Object.fromEntries(Object.entries(roles).map(([name, given]) => [name, <RoleName key={name} {...given} />])),
        who: who(actor, 'audit.server'),
        person: who(person, 'audit.somebody'),
        project: project?.name ?? <FormattedMessage id="audit.hidden_project" />,
        what: permissions && <FormattedList value={permissions.map(p => <Permission key={p} name={p} />)} />,
      }}
    />
  )
}

const fixedRoles = ['owner', 'admin', 'member', 'guest', 'manager', 'contributor', 'commenter', 'viewer'] as const

function RoleName({ role, custom_role }: Given) {
  const known = fixedRoles.find(r => r === role)
  return custom_role?.name ?? (known ? <FormattedMessage id={`role.${known}`} /> : role)
}
