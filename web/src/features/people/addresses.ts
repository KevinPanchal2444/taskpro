/** Splits what was typed or pasted, one address per line or with commas, and says which ones cannot be right. */
export function readAddresses(text: string) {
  const all = [
    ...new Set(
      text
        .split(/[\s,;]+/)
        .filter(Boolean)
        .map(a => a.toLowerCase()),
    ),
  ]
  const good = all.filter(a => /^[^@]+@[^@.]+(\.[^@.]+)+$/.test(a))
  return { good, wrong: all.filter(a => !good.includes(a)) }
}
