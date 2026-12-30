/**
 * Texts that the first page of the built app does without, by the first part of their names. Every page that needs a group
 * imports the file of its name beside this one. vite.config.ts takes them apart; everywhere else all texts are one file.
 */
export const groups = {
  work: /^(bin|category|colour|comment|conflict|description|draft|due|editor|file|history|labels|priority|status|stream|subtasks|task|tasks|work)\./,
  // A page with one task does without these three. An invitation and the words for who sees a project are also a part of
  // pages without projects.
  projects: /^project\.(?!invite|seen)/,
  lists: /^(board|calendar|filter|list|view)\./,
  search: /^(commands|keys|search)\./,
  account: /^(address|forgot|invitation|profile|reset|security|sessions|setup)\./,
}
export const groupOf = (text: string) => (Object.keys(groups) as (keyof typeof groups)[]).find(name => groups[name].test(text))
