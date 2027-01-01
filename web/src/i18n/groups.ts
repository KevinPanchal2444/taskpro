/**
 * Texts that the first page of the built app does without, by the first part of their names. Every page that needs a group
 * imports the file of its name beside this one. vite.config.ts takes them apart; everywhere else all texts are one file.
 */
export const groups = {
  // An open task has many words that lists, boards and calendars do without.
  details: /^(comment|conflict|description|draft|editor|file|history|stream|watch)\.|^links\.(add|name)$|^task\.((add|link|short)\.|extra\.(add|all|change)$)/,
  // The linked tasks and the dialog for them, whose scripts come when there are any.
  links: /^links\./,
  // The bar that changes many tasks at once, whose script comes when somebody chooses some.
  many: /^many\./,
  // The dialog that moves tasks to another project, and the entries that open it.
  transfer: /^transfer\./,
  export: /^export\.(?!title)/,
  import: /^import\.(?!title)/,
  webhooks: /^webhooks\.(?!title)/,
  people: /^(invitations|invite|people|role)\.(?!title)/,
  // What is defined for a workspace or a project.
  settings: /^(colour|fields|types)\.|^workspace\.(delete|members_create_tokens)|^status\.(?!deleted)/,
  work: /^(bin|category|due|labels|priority|status|subtasks|task|tasks|work)\./,
  // A page with one task does without these three. An invitation and the words for who sees a project are also a part of
  // pages without projects.
  projects: /^project\.(?!invite|seen)/,
  lists: /^(board|calendar|filter|list|view)\./,
  search: /^(commands|keys|search)\./,
  inbox: /^inbox\./,
  admin: /^admin\.(?!title)/,
  // A workspace is left on the page of the account, and a dead link leads to pages without a frame.
  account: /^link\.none$|^workspace\.(leave|left|list|stay)(\.|$)|^field\.(address|password|timezone)|^password\.(?!hide|show)|^(address|again|forgot|invitation|mails|profile|reset|second_step|security|sessions|setup|sign_in|sign_on|tokens)\./,
}
export const groupOf = (text: string) => (Object.keys(groups) as (keyof typeof groups)[]).find(name => groups[name].test(text))
