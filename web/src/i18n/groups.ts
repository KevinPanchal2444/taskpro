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
  audit: /^audit\.(?!title)/,
  // What one may do in words. The roles that come with the program are among the people.
  roles: /^roles\.(?!title)/,
  people: /^(invitations|invite|people|role)\.(?!title)|^project\.seen/,
  // What is defined for a workspace or a project.
  settings: /^(colour|fields|types)\.|^workspace\.(delete|fields|general|keep|members_create|save|name\.missing|slug\.|types)|^(audit|roles)\.title$|^status\.(?!deleted)/,
  work: /^(bin|category|due|labels|priority|status|subtasks|task|tasks|work)\./,
  // A page with one task does without these three. An invitation is also a part of pages without projects,
  // and the words for who sees a project stand on the page of its people.
  projects: /^project\.(?!invite|seen)/,
  lists: /^(board|calendar|filter|list|view)\./,
  search: /^(commands|keys|search)\./,
  inbox: /^inbox\./,
  admin: /^admin\.(?!title$|(state|jobs?)\.)/,
  // How the server is, in many words, and what it does in the background.
  state: /^admin\.(state|jobs?)\./,
  // A workspace is left on the page of the account, and a dead link leads to pages without a frame.
  account: /^link\.none$|^workspace\.(leave|left|list|none|stay)(\.|$)|^field\.(address|password|timezone)|^password\.(?!hide|show)|^(address|again|data|forgot|invitation|mails|profile|reset|second_step|security|sessions|setup|sign_in|sign_on|tokens)\./,
}
export const groupOf = (text: string) => (Object.keys(groups) as (keyof typeof groups)[]).find(name => groups[name].test(text))
