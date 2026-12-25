const digits = '0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz'

/**
 * A place between two others in the manual order. It only shows a moved task at once; the server counts the real one and
 * needs no more than the neighbours. Two with the same rank stand by their ids, and there is nothing between them.
 */
export function rankBetween(above = '', below?: string) {
  if (below !== undefined && above >= below) return above
  let rank = ''
  for (let i = 0; ; i++) {
    const from = i < above.length ? digits.indexOf(above[i]!) : 0
    const to = below === undefined ? digits.length : i < below.length ? digits.indexOf(below[i]!) : 0
    if (to - from > 1) return rank + digits[Math.floor((from + to) / 2)]
    rank += digits[from]
    if (from !== to) below = undefined
  }
}
