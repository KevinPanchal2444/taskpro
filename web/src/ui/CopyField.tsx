import type { ReactNode } from 'react'
import { IconButton } from './Button'
import { TextField } from './fields'
import { complain, say } from './messages'

type Props = { label: string; help?: string; value: string; /** Of the button. */ name: string; copied: ReactNode; notCopied: ReactNode }

/** Something that is only there to be copied. */
export function CopyField({ label, help, value, name, copied, notCopied }: Props) {
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(value)
      say(copied)
    } catch {
      complain(notCopied)
    }
  }
  return (
    <div className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-2">
      <TextField
        label={label}
        help={help}
        readOnly
        value={value}
        onFocus={e => {
          e.target.select()
          e.target.scrollIntoView({ block: 'nearest' }) // WebKit does not do it by itself any more once the text is marked
        }}
      />
      <IconButton icon="link-simple" name={name} onClick={copy} />
    </div>
  )
}
