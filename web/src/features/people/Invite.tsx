import { RadioGroup } from 'radix-ui'
import { useRef, useState, type FormEvent } from 'react'
import { invitations, people, roles, type Role } from '../../demo/people'
import { Dialog } from '../../ui/Dialog'
import { Icon } from '../../ui/Icon'
import { say } from '../../ui/messages'
import { addDays, today } from '../tasks/dates'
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
        <label className="field">
          Mail addresses
          <textarea
            ref={field}
            value={text}
            onChange={e => {
              setText(e.target.value)
              setWrong('')
            }}
            aria-invalid={!!wrong || undefined}
            aria-describedby={wrong ? 'addresses-wrong' : 'addresses-help'}
          />
        </label>
        {wrong ? (
          <p className="wrong" id="addresses-wrong" role="alert">
            <Icon name="warning" />
            {wrong}
          </p>
        ) : (
          <small className="help" id="addresses-help">
            Several with commas or on lines of their own
          </small>
        )}
        <div className="field">
          <span id="role-name">Role</span>
          <RadioGroup.Root className="roles" aria-labelledby="role-name" value={role} onValueChange={value => setRole(value as Role)}>
            {(['admin', 'member', 'guest'] as const).map(id => (
              <RadioGroup.Item key={id} value={id}>
                <strong>{roles[id].name}</strong>
                <small>{roles[id].may}</small>
              </RadioGroup.Item>
            ))}
          </RadioGroup.Root>
        </div>
        <div className="ends">
          <button type="button" className="button" onClick={onClose}>
            Cancel
          </button>
          <button className="button main">Send invitation</button>
        </div>
      </form>
    </Dialog>
  )
}
