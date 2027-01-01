import '../../i18n/people'
import '../../i18n/roles'
import { useSuspenseQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { FormattedMessage } from 'react-intl'
import type { RoleItem, WorkspaceBody } from '../../api/gen/types'
import { isWithin, roles } from '../../api/roles'
import { useDialog } from '../../api/useDialog'
import { Button } from '../../ui/Button'
import { MarginPart } from '../../ui/small'
import { Can } from './Can'
import { fixed } from './permissions'
import { Unfold } from './Unfold'

type Scope = RoleItem['scope']
type Opened = { what: 'edit' | 'delete'; scope: Scope; role?: RoleItem; open: boolean }

/** The roles that come with the program, to read, and those of the workspace's own, to make and change. */
export function Roles({ workspace }: { workspace: WorkspaceBody }) {
  const { data } = useSuspenseQuery(roles(workspace.id))
  const [opened, setOpened] = useState<Opened>()
  const edit = useDialog(() => import('./RoleDialogs').then(m => m.EditRole))
  const remove = useDialog(() => import('./RoleDialogs').then(m => m.DeleteRole))
  const begin = (what: Opened['what'], scope: Scope, role?: RoleItem) => {
    setOpened({ what, scope, role, open: true })
    void (what === 'edit' ? edit : remove).load()
  }
  const onClose = () => setOpened(old => old && { ...old, open: false })
  // A role for projects counts in the projects of others too, so it takes the rights over all of them.
  const mayMake = (scope: Scope) => scope === 'workspace' || isWithin(['projects.manage_open', 'projects.join'], workspace.permissions)
  // Whoever has the role gets another one, and that is changing people.
  const mayDelete = (r: RoleItem) => r.scope === 'project' || !r.people || workspace.permissions.includes('members.manage')
  const isOpen = (what: Opened['what']) => !!opened?.open && opened.what === what
  return (
    <>
      {(['workspace', 'project'] as const).map(scope => (
        <MarginPart key={scope} margin={<FormattedMessage id={`roles.${scope}`} />} as="div">
          <p className="max-w-[40rem] px-2 pt-3 pb-2 max-medium:px-4">
            <FormattedMessage id={`roles.${scope}.text`} />
          </p>
          <ul>
            {data
              .filter(r => r.scope === scope)
              .toSorted((a, b) => a.name.localeCompare(b.name))
              .map(r => (
                <Unfold key={r.id} id={r.id} name={r.name} note={<Use role={r} />}>
                  <Can scope={scope} permissions={r.permissions} />
                  {r.may_change ? (
                    <div className="flex flex-wrap gap-2 pt-2">
                      <Button onClick={() => begin('edit', scope, r)}>
                        <FormattedMessage id="roles.change" />
                      </Button>
                      {mayDelete(r) && (
                        <Button onClick={() => begin('delete', scope, r)}>
                          <FormattedMessage id="roles.delete" />
                        </Button>
                      )}
                    </div>
                  ) : (
                    <p className="text-muted">
                      <FormattedMessage id="roles.above" />
                    </p>
                  )}
                </Unfold>
              ))}
            {Object.entries(fixed[scope]).map(([role, permissions]) => (
              <Unfold key={role} name={<FormattedMessage id={`role.${role as 'owner'}`} />} note={<FormattedMessage id="roles.fixed" />}>
                <Can scope={scope} permissions={permissions} />
              </Unfold>
            ))}
          </ul>
          {mayMake(scope) && (
            <div className="mt-2 px-2 max-medium:px-4">
              <Button data-new-role={scope} onClick={() => begin('edit', scope)}>
                <FormattedMessage id={`roles.new.${scope}`} />
              </Button>
            </div>
          )}
        </MarginPart>
      ))}
      {opened && edit.show({ workspace, scope: opened.scope, role: opened.role, open: isOpen('edit'), onClose })}
      {opened?.role && remove.show({ workspace, all: data, role: opened.role, open: isOpen('delete'), onClose })}
    </>
  )
}

export const Use = ({ role: { scope, people, projects } }: { role: RoleItem }) => <FormattedMessage id={`roles.use.${scope}`} values={{ people, projects }} />
