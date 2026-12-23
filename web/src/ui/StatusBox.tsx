import type { CSSProperties } from 'react'

export type Category = 'backlog' | 'todo' | 'in_progress' | 'done' | 'cancelled'
export type Swatch = 'gray' | 'blue' | 'cyan' | 'green' | 'amber' | 'red' | 'pink' | 'violet'

export const swatch = (colour: Swatch) => ({ '--c': `var(--swatch-${colour})` }) as CSSProperties

/** The box: one drawing for every status. The shape says how far something is, and the styles move between the shapes. */
export function StatusBox({ category, colour }: { category: Category; colour: Swatch }) {
  return (
    <svg className="box" viewBox="0 0 18 18" data-state={category} style={swatch(colour)} aria-hidden="true">
      <rect className="edge" x="1" y="1" width="16" height="16" rx="5" />
      <rect className="full" x="1" y="1" width="16" height="16" rx="5" />
      <path className="tickmark" pathLength="1" d="m5.3 9.3 2.5 2.5 5-5.5" />
      <path className="bar" pathLength="1" d="M5 9h8" />
    </svg>
  )
}
