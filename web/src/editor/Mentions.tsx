import type { Editor } from '@tiptap/core'
import { useEffect, useImperativeHandle, useState, type Ref } from 'react'
import { createPortal } from 'react-dom'
import { itemClass, menuClass } from '../ui/menuLooks'
import { Face } from '../ui/small'
import type { Person } from './Writer'

export type Mention = { from: number; to: number; typed: string }
const most = 6

/** What stands behind an @ that is being typed: up to two words, so that a full name can be written. */
export function mentionAt({ state }: Editor): Mention | undefined {
  const { $from, empty, from } = state.selection
  if (!empty || !$from.parent.isTextblock || $from.parent.type.spec.code || state.storedMarks?.some(m => m.type.name === 'code')) return
  const before = $from.parent.textBetween(Math.max(0, $from.parentOffset - 60), $from.parentOffset, undefined, '\ufffc')
  const typed = /(?:^|[\s(\ufffc])@([\p{L}\p{N}.'-]*(?: [\p{L}\p{N}.'-]*)?)$/u.exec(before)?.[1]
  return typed === undefined ? undefined : { from: from - typed.length - 1, to: from, typed }
}

const plain = (text: string) => text.normalize('NFKD').replace(/\p{M}/gu, '').toLocaleLowerCase()
/** Those with a word that begins with each of the typed ones. */
export const matching = (people: Person[], typed: string) => {
  const wanted = plain(typed).split(' ').filter(Boolean)
  return people.filter(p => wanted.every(w => plain(p.name).split(/\s+/).some(part => part.startsWith(w)))).slice(0, most)
}

/** The people who can be named here. The focus stays in the text, and the arrow keys and Enter work in the list. */
export function Mentions({ ref, id, editor, mention: { from, to, typed }, people }: { ref: Ref<{ press: (key: string) => boolean }>; id: string; editor: Editor; mention: Mention; people: Person[] }) {
  const [at, setAt] = useState(0)
  const [isShut, setShut] = useState(false)
  const found = isShut ? [] : matching(people, typed)
  const chosen = Math.min(at, found.length - 1)
  const pick = (person?: Person) => {
    if (person) editor.chain().focus().insertContentAt({ from, to }, [{ type: 'mention', attrs: { user: person.id } }, { type: 'text', text: ' ' }]).run()
  }
  useImperativeHandle(ref, () => ({
    press(key) {
      if (!found.length) return false
      const ways: Record<string, () => void> = {
        ArrowDown: () => setAt((chosen + 1) % found.length),
        ArrowUp: () => setAt((chosen + found.length - 1) % found.length),
        Enter: () => pick(found[chosen]),
        Tab: () => pick(found[chosen]),
        Escape: () => setShut(true),
      }
      if (!Object.hasOwn(ways, key)) return false
      ways[key]!()
      return true
    },
  }))
  // The focus stays in the text, so this is how a screen reader hears which one is chosen.
  const { dom } = editor.view
  useEffect(() => {
    if (chosen < 0) return
    const says = { 'aria-controls': id, 'aria-activedescendant': `${id}-${chosen}` }
    for (const [name, value] of Object.entries(says)) dom.setAttribute(name, value)
    return () => Object.keys(says).forEach(name => dom.removeAttribute(name))
  }, [dom, id, chosen])
  if (!found.length) return null
  const { left, bottom } = editor.view.coordsAtPos(from)
  return createPortal(
    <ul
      id={id}
      role="listbox"
      aria-label="@"
      className={`${menuClass} fixed w-[16rem] max-medium:inset-auto max-medium:max-h-none max-medium:w-[16rem] max-medium:rounded-float max-medium:p-[0.375rem]`}
      style={{ left: Math.min(left, innerWidth - 264), ...(bottom > innerHeight - 260 ? { bottom: innerHeight - bottom + 24 } : { top: bottom + 4 }) }}
    >
      {found.map((p, i) => (
        // eslint-disable-next-line jsx-a11y/click-events-have-key-events -- the keys come from the text, see press
        <li
          key={p.id}
          id={`${id}-${i}`}
          role="option"
          aria-selected={i === chosen}
          className={`${itemClass} aria-selected:bg-selected`}
          onPointerDown={e => e.preventDefault()}
          onClick={() => pick(p)}
        >
          <Face name={p.name} />
          <span className="truncate">{p.name}</span>
        </li>
      ))}
    </ul>,
    document.body,
  )
}
