// Not in Menu.tsx, because pages without a menu use these too and must not load its program.

/** What lies above the page beside the place it belongs to. */
export const floatClass = 'z-12 overflow-auto rounded-float bg-float p-[0.375rem] shadow-float'

/** Grows out of the button that opened it; on narrow screens it comes from below. */
export const menuClass =
  `${floatClass} max-h-[min(20rem,var(--radix-popper-available-height))] min-w-[13rem] origin-(--radix-popper-transform-origin) data-[state=closed]:animate-shrink data-[state=open]:animate-grow max-medium:inset-[auto_0_0] max-medium:m-0 max-medium:h-fit max-medium:max-h-[70dvh] max-medium:w-full max-medium:max-w-none max-medium:rounded-[20px_20px_0_0] max-medium:px-2 max-medium:pt-3 max-medium:pb-4 max-medium:shadow-[0_0_0_100vmax_color-mix(in_srgb,var(--veil)_42%,transparent)] max-medium:data-[state=closed]:animate-to-below max-medium:data-[state=open]:animate-from-below`
/** Besides its shade the present entry has the ring of the focus, unless the pointer brought it there. */
export const itemClass =
  'flex min-h-[2.125rem] cursor-pointer items-center gap-3 rounded-[7px] px-2 -outline-offset-2 select-none hover:bg-hover data-highlighted:bg-selected not-focus-visible:data-highlighted:outline-0 max-medium:min-h-[3rem] max-medium:px-3'
