export const isAddress = (text: string) => /^[^@<>]+@[^@.<>]+(\.[^@.<>]+)+$/.test(text)

/** Mail programs copy `Eve Ray <eve@example.com>` and `"Ray, Eve" <eve@example.com>`. No address before it is taken for a name. */
const named = /(?<![^\s,;])(?:"[^"\n]*"|[^,;\n<>"@])*<([^<>\s]*)>/g

/** Splits what was typed or pasted, one address per line or with commas, and says which ones cannot be right. */
export function readAddresses(text: string) {
  const all = [
    ...new Set(
      text
        .replace(named, ' $1 ')
        .split(/[\s,;]+/)
        .filter(Boolean)
        .map(a => a.toLowerCase()),
    ),
  ]
  const good = all.filter(isAddress)
  return { good, wrong: all.filter(a => !good.includes(a)) }
}
