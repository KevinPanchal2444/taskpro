import '../../i18n/search'
import '../../i18n/work'
import { FormattedMessage } from 'react-intl'
import { Dialog } from '../../ui/Dialog'
import { command, searchKeys } from './command'
import { SingleKeysSwitch } from './SingleKeysSwitch'

const always = [
  ['search', searchKeys],
  ['open', 'Enter'],
  ['close', 'Esc'],
  ['move_card', 'Ctrl Shift ← ↑ → ↓'],
  ['save', `${command} Enter`],
] as const
const single = [
  ['new', 'C'],
  ['next', 'J'],
  ['previous', 'K'],
  ['edit', 'E'],
  ['status', 'S'],
  ['assignee', 'A'],
  ['priority', 'P'],
  ['due', 'D'],
  ['labels', 'L'],
  ['move', 'M'],
  ['keys', '?'],
] as const

/** Every key that does something, and the switch for single letters. */
export function Keys({ open, onClose }: { open: boolean; onClose: () => void }) {
  return (
    <Dialog title={<FormattedMessage id="keys.title" />} open={open} onClose={onClose} returnTo={() => document.querySelector('main')} wide>
      <div className="px-2 pb-2">
        <List keys={always} />
        <SingleKeysSwitch />
        <List keys={single} />
      </div>
    </Dialog>
  )
}

const List = ({ keys }: { keys: typeof always | typeof single }) => (
  <dl className="m-0 pt-3">
    {keys.map(([name, key]) => (
      <div key={name} className="flex flex-wrap items-center justify-between gap-x-6 gap-y-1 border-be border-line py-[0.375rem]">
        <dt>
          <FormattedMessage id={`keys.${name}`} />
        </dt>
        <dd className="m-0 flex gap-1">
          {key.split(' ').map(k => (
            <kbd key={k} className="[font-family:inherit] min-w-[1.5rem] rounded-[5px] bg-ink/7 px-[0.375rem] py-[2px] text-center text-small font-[500]">
              {k}
            </kbd>
          ))}
        </dd>
      </div>
    ))}
  </dl>
)
