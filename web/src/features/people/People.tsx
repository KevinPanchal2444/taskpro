import { useState } from 'react'
import { invitations, people, roles, type Person, type Role } from '../../demo/people'
import { me } from '../../demo/tasks'
import { buttonLooks, plainClass } from '../../ui/Button'
import { Dialog, endsClass } from '../../ui/Dialog'
import { Glide } from '../../ui/Glide'
import { Icon } from '../../ui/Icon'
import { Menu, MenuItem } from '../../ui/Menu'
import { say } from '../../ui/messages'
import { Face, MarginPart } from '../../ui/small'
import { HeadButton, PageHead } from '../navigation'
import { shortDay } from '../tasks'
import { Invite } from './Invite'

const personClass =
  'grid min-h-[3rem] grid-cols-[2rem_minmax(0,1fr)_minmax(0,1.2fr)_9.5rem_var(--control-list)] items-center gap-x-3 gap-y-0 rounded-control px-2 [transition:background_var(--time-quick)] *:first:max-medium:size-[2rem] *:first:max-medium:row-[1/span_3] *:first:@max-page-medium/page:row-[1/span_3] hover:bg-hover max-medium:grid-cols-[2.5rem_minmax(0,1fr)_3rem] max-medium:rounded-none max-medium:py-2 max-medium:ps-4 max-medium:pe-1 @max-page-medium/page:grid-cols-[2rem_minmax(0,1fr)_var(--control-list)] @max-page-medium/page:py-2'
const personButtonClass = `${plainClass} -col-2 max-medium:col-3 max-medium:row-[1/span_3] max-medium:size-[3rem] @max-page-medium/page:col-3 @max-page-medium/page:row-[1/span_3]`

export function People() {
  const all = people.use()
  const open = invitations.use()
  const [inviting, setInviting] = useState(false)
  const [leaving, setLeaving] = useState<{ person: Person; open: boolean }>()
  return (
    <>
      <PageHead title="People" person={me}>
        <HeadButton icon="plus" onClick={() => setInviting(true)}>
          Invite people
        </HeadButton>
      </PageHead>
      <Glide>
        {(Object.keys(roles) as Role[])
          .filter(role => all.some(p => p.role === role))
          .map(role => (
            <MarginPart key={role} margin={roles[role].name}>
              {all
                .filter(p => p.role === role)
                .map(p => (
                  <PersonRow key={p.address} person={p} onRemove={() => setLeaving({ person: p, open: true })} />
                ))}
            </MarginPart>
          ))}
        {open.length > 0 && (
          <MarginPart margin="Invited">
            {open.map(i => (
              <li className={personClass} data-person-row key={i.address} data-glide={i.address}>
                <Face name={i.address} />
                <span className="truncate">{i.address}</span>
                <span className="truncate text-muted @max-page-medium/page:col-2 max-medium:col-2">As {roles[i.role].name.toLowerCase()}</span>
                <span className="truncate text-muted @max-page-medium/page:col-2 max-medium:col-2">Ends on {shortDay(i.ends)}</span>
                <button
                  className={personButtonClass}
                  aria-label={`Withdraw the invitation for ${i.address}`}
                  title="Withdraw invitation"
                  onClick={() => withdraw(i.address)}
                >
                  <Icon name="x" />
                </button>
              </li>
            ))}
          </MarginPart>
        )}
      </Glide>
      <Invite open={inviting} onClose={() => setInviting(false)} />
      <RemovePerson {...leaving} onClose={() => setLeaving(old => old && { ...old, open: false })} />
    </>
  )
}

function withdraw(address: string) {
  const old = invitations.get()
  invitations.set(all => all.filter(i => i.address !== address))
  document.querySelector<HTMLElement>('main')?.focus()
  say(`The invitation for ${address} is withdrawn`, { name: 'Undo', run: () => invitations.set(() => old) })
}

function setRole(person: Person, role: Role) {
  const change = (to: Role) => people.set(all => all.map(p => (p.address === person.address ? { ...p, role: to } : p)))
  change(role)
  say(`${person.name} is ${roles[role].name.toLowerCase()} now`, { name: 'Undo', run: () => change(person.role) })
}

function PersonRow({ person, onRemove }: { person: Person; onRemove: () => void }) {
  return (
    <li className={personClass} data-person-row data-glide={person.address}>
      <Face name={person.name} />
      <span className="truncate">{person.name}</span>
      <span className="truncate text-muted @max-page-medium/page:col-2 max-medium:col-2">{person.address}</span>
      <span className="truncate text-muted @max-page-medium/page:col-2 max-medium:col-2">{person.since}</span>
      {/* An admin cannot change an owner. */}
      {person.role !== 'owner' && (
        <Menu
          name={person.name}
          align="end"
          trigger={
            <button className={personButtonClass} aria-label={`Change ${person.name}`} data-person={person.address}>
              <Icon name="dots-three" />
            </button>
          }
        >
          {(['admin', 'member', 'guest'] as const)
            .filter(role => role !== person.role)
            .map(role => (
              <MenuItem key={role} icon="user" onPick={() => setRole(person, role)}>
                Make {role}
              </MenuItem>
            ))}
          <MenuItem icon="trash" danger onPick={onRemove}>
            Remove from workspace
          </MenuItem>
        </Menu>
      )}
    </li>
  )
}

function RemovePerson({ person, open = false, onClose }: { person?: Person; open?: boolean; onClose: () => void }) {
  const remove = () => {
    if (!person) return
    onClose()
    people.set(all => all.filter(p => p.address !== person.address))
    say(`${person.name} is removed`)
  }
  const returnTo = () => document.querySelector<HTMLElement>(`[data-person="${person?.address}"]`) ?? document.querySelector<HTMLElement>('main')
  return (
    <Dialog title={`Remove ${person?.name}?`} open={open} onClose={onClose} returnTo={returnTo}>
      <p className="mt-3">They lose access at once. Their tasks and comments stay, and their tasks keep their name until somebody else takes them.</p>
      <div className={endsClass}>
        <button className={buttonLooks.normal} onClick={onClose}>
          Keep {person?.name.split(' ')[0]}
        </button>
        <button className={buttonLooks.delete} onClick={remove}>
          Remove {person?.name.split(' ')[0]}
        </button>
      </div>
    </Dialog>
  )
}
