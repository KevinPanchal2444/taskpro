import { useState } from 'react'
import { invitations, people, roles, type Person, type Role } from '../../demo/people'
import { me } from '../../demo/tasks'
import { Dialog } from '../../ui/Dialog'
import { Glide } from '../../ui/Glide'
import { Icon } from '../../ui/Icon'
import { Menu, MenuItem } from '../../ui/Menu'
import { say } from '../../ui/messages'
import { Face, MarginPart } from '../../ui/small'
import { PageHead } from '../navigation'
import { shortDay } from '../tasks'
import { Invite } from './Invite'

export function People() {
  const all = people.use()
  const open = invitations.use()
  const [inviting, setInviting] = useState(false)
  const [leaving, setLeaving] = useState<{ person: Person; open: boolean }>()
  return (
    <>
      <PageHead title="People" person={me}>
        <button className="button main" onClick={() => setInviting(true)}>
          <Icon name="plus" />
          Invite people
        </button>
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
              <li className="person" key={i.address} data-glide={i.address}>
                <Face name={i.address} />
                <span>{i.address}</span>
                <span className="address">As {roles[i.role].name.toLowerCase()}</span>
                <span className="since">Ends on {shortDay(i.ends)}</span>
                <button
                  className="plain"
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
    <li className="person" data-glide={person.address}>
      <Face name={person.name} />
      <span>{person.name}</span>
      <span className="address">{person.address}</span>
      <span className="since">{person.since}</span>
      {/* An admin cannot change an owner. */}
      {person.role !== 'owner' && (
        <Menu
          name={person.name}
          align="end"
          trigger={
            <button className="plain" aria-label={`Change ${person.name}`} data-person={person.address}>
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
      <p className="says">They lose access at once. Their tasks and comments stay, and their tasks keep their name until somebody else takes them.</p>
      <div className="ends">
        <button className="button" onClick={onClose}>
          Keep {person?.name.split(' ')[0]}
        </button>
        <button className="button delete" onClick={remove}>
          Remove {person?.name.split(' ')[0]}
        </button>
      </div>
    </Dialog>
  )
}
