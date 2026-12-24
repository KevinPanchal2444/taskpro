import type { CSSProperties } from 'react'

export type Category = 'backlog' | 'todo' | 'in_progress' | 'done' | 'cancelled'
export type Swatch = 'gray' | 'blue' | 'cyan' | 'green' | 'amber' | 'red' | 'pink' | 'violet'

export const swatch = (colour: Swatch) => ({ '--c': `var(--swatch-${colour})` }) as CSSProperties

const fullLooks: Record<Category, string> = {
  backlog: '[clip-path:inset(100%_0_0_0)]',
  todo: '[clip-path:inset(100%_0_0_0)]',
  in_progress: '[clip-path:inset(50%_0_0_0)]',
  done: '[clip-path:inset(0)]',
  cancelled: '[clip-path:inset(100%_0_0_0)]',
}
const hiddenTickClass = 'stroke-sheet [stroke-dashoffset:1.02] [transition:stroke-dashoffset_var(--time-quick)_ease-out]'
const tickLooks: Record<Category, string> = {
  backlog: hiddenTickClass,
  // Under the pointer the empty box shows what a press does.
  todo: `${hiddenTickClass} group-hover/tick:stroke-(--c) group-hover/tick:[stroke-dashoffset:0]`,
  in_progress: hiddenTickClass,
  done: 'stroke-sheet [stroke-dashoffset:0] [transition:stroke-dashoffset_var(--time-move)_var(--curve-arrive)_110ms]',
  cancelled: hiddenTickClass,
}

/** The box: one drawing for every status. The shape says how far something is, and the styles move between the shapes. */
export function StatusBox({ category, colour }: { category: Category; colour: Swatch }) {
  return (
    <svg
      className="size-[1.125rem] fill-none stroke-[1.75] transition-[scale] duration-move ease-arrive [stroke-linecap:round] [stroke-linejoin:round]"
      viewBox="0 0 18 18"
      data-state={category}
      style={swatch(colour)}
      aria-hidden="true"
    >
      <rect className={category === 'backlog' ? 'stroke-(--c) [stroke-dasharray:2.6_2.7]' : 'stroke-(--c)'} x="1" y="1" width="16" height="16" rx="5" />
      <rect className={`fill-(--c) transition-[clip-path] duration-move ease-arrive ${fullLooks[category]}`} x="1" y="1" width="16" height="16" rx="5" />
      <path className={`stroke-2 [stroke-dasharray:1.02] ${tickLooks[category]}`} pathLength="1" d="m5.3 9.3 2.5 2.5 5-5.5" />
      <path
        className={`stroke-(--c) [stroke-dasharray:1.02] ${category === 'cancelled' ? '[stroke-dashoffset:0]' : 'opacity-0 [stroke-dashoffset:1.02]'}`}
        pathLength="1"
        d="M5 9h8"
      />
    </svg>
  )
}
