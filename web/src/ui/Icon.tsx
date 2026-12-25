/** All symbols come once, as a part of the page. Asked for as "/symbols.svg#name", each icon would be a question of its own. */
const symbols = document.createElement('div')
symbols.hidden = true
document.body.append(symbols)
void fetch('/symbols.svg')
  .then(answer => answer.text())
  .then(picture => symbols.append(new DOMParser().parseFromString(picture, 'image/svg+xml').documentElement))
  .catch(() => undefined) // Everything has a word or a name besides its symbol.

/**
 * A symbol of the Phosphor set, from design/icons. It says nothing to screen readers, so there is always a word or a name
 * beside it. `className` holds its size and replaces the usual one.
 */
export function Icon({ name, className = 'text-[1.125rem]' }: { name: string; className?: string }) {
  return (
    <svg className={`size-[1em] fill-current ${className}`} viewBox="0 0 256 256" aria-hidden="true">
      <use href={`#symbol-${name}`} />
    </svg>
  )
}
