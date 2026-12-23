import { DropdownMenu } from 'radix-ui'
import type { ReactNode } from 'react'
import { Icon } from './Icon'

type MenuProps = { name: string; trigger: ReactNode; children: ReactNode; align?: 'start' | 'end' }

/** The button may be gone together with what the menu deleted. Then the page gets the focus, not nothing. */
const keepFocus = () => setTimeout(() => document.activeElement === document.body && document.querySelector('main')?.focus())

export function Menu({ name, trigger, children, align = 'start' }: MenuProps) {
  return (
    <DropdownMenu.Root>
      <DropdownMenu.Trigger asChild>{trigger}</DropdownMenu.Trigger>
      <DropdownMenu.Portal>
        <DropdownMenu.Content
          className="menu"
          aria-label={name}
          aria-labelledby={undefined}
          align={align}
          sideOffset={6}
          collisionPadding={8}
          onCloseAutoFocus={keepFocus}
        >
          {children}
        </DropdownMenu.Content>
      </DropdownMenu.Portal>
    </DropdownMenu.Root>
  )
}

export const MenuLine = DropdownMenu.Separator
export function MenuItem({ icon, children, danger, onPick }: { icon: string; children: ReactNode; danger?: boolean; onPick: () => void }) {
  return (
    <DropdownMenu.Item className={danger ? 'danger' : undefined} onSelect={onPick}>
      <Icon name={icon} />
      {children}
    </DropdownMenu.Item>
  )
}

/** `typed` is what one types to jump to the entry, if the text begins with something else, such as the letters of a person. */
export type Choice<T> = { value: T; text: ReactNode; typed?: string; hint?: string }

/** A button that opens a short list with one chosen entry. */
export function ChoiceMenu<T>({
  choices,
  chosen,
  onPick,
  ...menu
}: Omit<MenuProps, 'children'> & { choices: Choice<T>[]; chosen: T; onPick: (value: T) => void }) {
  return (
    <Menu {...menu}>
      <DropdownMenu.RadioGroup value={String(choices.findIndex(c => c.value === chosen))} onValueChange={at => onPick(choices[Number(at)]!.value)}>
        {choices.map((c, at) => (
          <DropdownMenu.RadioItem key={at} value={String(at)} textValue={c.typed}>
            {c.text}
            {c.hint && <span className="hint num">{c.hint}</span>}
            <DropdownMenu.ItemIndicator asChild>
              <span className="chosen-mark">
                <Icon name="check" />
              </span>
            </DropdownMenu.ItemIndicator>
          </DropdownMenu.RadioItem>
        ))}
      </DropdownMenu.RadioGroup>
    </Menu>
  )
}
