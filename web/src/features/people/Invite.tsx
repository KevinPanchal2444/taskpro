import { useRef, useState, type FormEvent } from 'react'
import { invitations, people, roles, type Role } from '../../demo/people'
import { buttonLooks } from '../../ui/Button'
import { Dialog, endsClass } from '../../ui/Dialog'
import { Choices, TextArea } from '../../ui/fields'
import { say } from '../../ui/messages'
import { addDays, today } from '../tasks'
import { readAddresses } from './addresses'

export function Invite({ open, onClose }: { open: boolean; onClose: () => void }) {
  const [text, setText] = useState('')
  const [role, setRole] = useState<Role>('member')
  const [wrong, setWrong] = useState('')
  const field = useRef<HTMLTextAreaElement>(null)

  const problem = () => {
    const { good, wrong } = readAddresses(text)
    if (wrong.length) return `Not an address: ${wrong.join(', ')}.`
    if (!good.length) return 'Write at least one address.'
    const known = good.filter(a => people.get().some(p => p.address === a) || invitations.get().some(i => i.address === a))
    return known.length ? `Already here or invited: ${known.join(', ')}.` : ''
  }
  const send = (e: FormEvent) => {
    e.preventDefault()
    const found = problem()
    setWrong(found)
    if (found) return field.current?.focus()
    const { good } = readAddresses(text)
    invitations.set(all => [...all, ...good.map(address => ({ address, role, ends: addDays(today(), 7) }))])
    setText('')
    onClose()
    say(good.length === 1 ? `Invitation sent to ${good[0]}` : `${good.length} invitations sent`)
  }
  return (
    <Dialog title="Invite people" open={open} onClose={onClose}>
      <form onSubmit={send} noValidate>
        <TextArea
          ref={field}
          label="Mail addresses"
          help="Several with commas or on lines of their own"
          wrong={wrong}
          value={text}
          onChange={e => {
            setText(e.target.value)
            setWrong('')
          }}
        />
        <Choices
          label="Role"
          name="role"
          choices={(['admin', 'member', 'guest'] as const).map(id => ({ value: id, name: roles[id].name, help: roles[id].may }))}
          chosen={role}
          onChange={e => setRole(e.target.value as Role)}
        />
        <div className={endsClass}>
          <button type="button" className={buttonLooks.normal} onClick={onClose}>
            Cancel
          </button>
          <button className={buttonLooks.main}>Send invitation</button>
        </div>
      </form>
    </Dialog>
  )
}
