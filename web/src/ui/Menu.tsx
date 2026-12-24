import { DropdownMenu } from 'radix-ui'
import type { ReactNode } from 'react'
import { Icon } from './Icon'

type MenuProps = { name: string; trigger: ReactNode; children: ReactNode; align?: 'start' | 'end' }

/** Grows out of the button that opened it; on narrow screens it comes from below. */
export const menuClass =
  'z-12 max-h-[min(20rem,var(--radix-popper-available-height))] min-w-[13rem] origin-(--radix-popper-transform-origin) overflow-auto rounded-float bg-float p-[0.375rem] shadow-float data-[state=closed]:animate-shrink data-[state=open]:animate-grow max-medium:inset-[auto_0_0] max-medium:m-0 max-medium:h-fit max-medium:max-h-[70dvh] max-medium:w-full max-medium:max-w-none max-medium:rounded-[20px_20px_0_0] max-medium:px-2 max-medium:pt-3 max-medium:pb-4 max-medium:shadow-[0_0_0_100vmax_color-mix(in_srgb,var(--veil)_42%,transparent)] max-medium:data-[state=closed]:animate-to-below max-medium:data-[state=open]:animate-from-below'
const itemClass =
  'flex min-h-[2.125rem] cursor-pointer items-center gap-3 rounded-[7px] px-2 outline-0 select-none hover:bg-hover data-highlighted:bg-selected max-medium:min-h-[3rem] max-medium:px-3'

/** The button may be gone together with what the menu deleted. Then the page gets the focus, not nothing. */
const keepFocus = () => setTimeout(() => document.activeElement === document.body && document.querySelector('main')?.focus())

export function Menu({ name, trigger, children, align = 'start' }: MenuProps) {
  return (
    <DropdownMenu.Root>
      <DropdownMenu.Trigger asChild>{trigger}</DropdownMenu.Trigger>
      <DropdownMenu.Portal>
        <DropdownMenu.Content
          className={menuClass}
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

export const MenuLine = () => <DropdownMenu.Separator className="mx-[0.5rem] my-[0.375rem] h-px bg-line" />
export function MenuItem({ icon, children, danger, onPick }: { icon: string; children: ReactNode; danger?: boolean; onPick: () => void }) {
  return (
    <DropdownMenu.Item className={danger ? `${itemClass} text-danger` : itemClass} onSelect={onPick}>
      <Icon name={icon} className={danger ? 'text-[1.125rem]' : 'text-[1.125rem] text-muted'} />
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
