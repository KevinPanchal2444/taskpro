/**
 * Texts that the first page of the built app does without, by the first part of their names. Every page that needs a group
 * imports the file of its name beside this one. vite.config.ts takes them apart; everywhere else all texts are one file.
 */
export const groups = {
  // An invitation and the words for who sees a project are also a part of pages without projects.
  work: /^(bin|category|colour|comment|conflict|description|draft|due|editor|file|history|labels|priority|project(?!\.(invite|seen))|status|stream|subtasks|task|tasks|work)\./,
  // A page with one task does without these two.
  lists: /^(board|filter|list)\./,
  search: /^(commands|keys|search)\./,
  account: /^(address|forgot|invitation|profile|reset|security|sessions|setup)\./,
}
export const groupOf = (text: string) => (Object.keys(groups) as (keyof typeof groups)[]).find(name => groups[name].test(text))
