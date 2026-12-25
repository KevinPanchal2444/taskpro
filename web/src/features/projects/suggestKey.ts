/**
 * Makes the key of a project from its name: the first letters of several words, or the beginning of one. It is always a
 * valid one, also for a name in Greek, and none of those that are `taken`.
 */
export function suggestKey(name: string, taken: string[]) {
  const words = name
    .normalize('NFKD')
    .replace(/\p{M}/gu, '')
    .toUpperCase()
    .split(/[^A-Z0-9]+/)
    .filter(Boolean)
  const letters = (words.length > 1 ? words.map(w => w[0]).join('') : (words[0] ?? '')).replace(/^\d+/, '').slice(0, words.length > 1 ? 5 : 3)
  const isFree = (key: string) => key.length > 1 && !taken.includes(key)
  if (isFree(letters)) return letters
  for (let n = 2; ; n++) if (isFree(`${letters || 'P'}${n}`)) return `${letters || 'P'}${n}`
}
