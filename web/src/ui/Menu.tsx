import { DropdownMenu } from 'radix-ui'
import type { ReactNode } from 'react'
import { Icon } from './Icon'
import { itemClass, menuClass } from './menuLooks'

type MenuProps = { name: string; trigger: ReactNode; children: ReactNode; align?: 'start' | 'end'; isOpenAtFirst?: boolean; onClosed?: () => void }

/** The button may be gone together with what the menu deleted. Then the page gets the focus, not nothing. */
const keepFocus = () => setTimeout(() => document.activeElement === document.body && document.querySelector('main')?.focus())

export function Menu({ name, trigger, children, align = 'start', isOpenAtFirst, onClosed }: MenuProps) {
  return (
    <DropdownMenu.Root defaultOpen={isOpenAtFirst}>
      <DropdownMenu.Trigger asChild>{trigger}</DropdownMenu.Trigger>
      <DropdownMenu.Portal>
        <DropdownMenu.Content
          className={menuClass}
          aria-label={name}
          aria-labelledby={undefined}
          align={align}
          sideOffset={6}
          collisionPadding={8}
          onCloseAutoFocus={e => {
            // It comes when the menu has faded out. The dialog that it opened may have the focus by then, and somebody types there.
            if (document.activeElement !== document.body) e.preventDefault()
            keepFocus()
            if (onClosed) setTimeout(onClosed) // when the button has the focus again
          }}
        >
          {children}
        </DropdownMenu.Content>
      </DropdownMenu.Portal>
    </DropdownMenu.Root>
  )
}

export const MenuLine = () => <DropdownMenu.Separator className="mx-[0.5rem] my-[0.375rem] h-px bg-line" />
export function MenuItem({ icon, children, danger, onPick }: { icon: string; children: ReactNode; danger?: boolean; onPick: () => void }) {
  return (
    <DropdownMenu.Item className={danger ? `${itemClass} text-danger` : itemClass} onSelect={onPick}>
      <Icon name={icon} className={danger ? 'text-[1.125rem]' : 'text-[1.125rem] text-muted'} />
      {children}
    </DropdownMenu.Item>
  )
}

/** An entry without a symbol, in a menu where none has one. */
export const MenuAction = ({ children, onPick }: { children: ReactNode; onPick: () => void }) => (
  <DropdownMenu.Item className={itemClass} onSelect={onPick}>
    {children}
  </DropdownMenu.Item>
)

/** One of several that can be chosen together. The menu stays open. */
export function MenuTick({ isOn, children, typed, onPick }: { isOn: boolean; children: ReactNode; typed?: string; onPick: (isOn: boolean) => void }) {
  return (
    <DropdownMenu.CheckboxItem className={itemClass} checked={isOn} onCheckedChange={onPick} onSelect={e => e.preventDefault()} textValue={typed}>
      {children}
      <DropdownMenu.ItemIndicator asChild>
        <span className="ms-auto text-[1rem]">
          <Icon name="check" />
        </span>
      </DropdownMenu.ItemIndicator>
    </DropdownMenu.CheckboxItem>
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
          <DropdownMenu.RadioItem className={itemClass} key={at} value={String(at)} textValue={c.typed}>
            {c.text}
            {c.hint && <span className="ms-auto ps-4 text-muted tabular-nums font-stretch-92%">{c.hint}</span>}
            <DropdownMenu.ItemIndicator asChild>
              <span className={c.hint ? 'text-[1rem]' : 'ms-auto text-[1rem]'}>
                <Icon name="check" />
              </span>
            </DropdownMenu.ItemIndicator>
          </DropdownMenu.RadioItem>
        ))}
      </DropdownMenu.RadioGroup>
    </Menu>
  )
}
