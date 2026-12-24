<!-- Made from server/internal/access/permissions.json by `go run ./tools/dev gen`. Do not edit. -->
# Permissions

## In a workspace

| Permission | Allows | Owner | Admin | Member | Guest |
|---|---|:-:|:-:|:-:|:-:|
| `workspace.read` | Open the workspace; see one's projects, search, receive changes | yes | yes | yes | own projects |
| `members.read` | See everybody in the workspace, with address | yes | yes | yes | no |
| `views.own` | Save filters, share them with people who can see the same | yes | yes | yes | yes |
| `labels.create` | Add a label | yes | yes | yes | no |
| `projects.create` | Create a project | yes | yes | switch | no |
| `labels.manage` | Rename and delete labels | yes | yes | no | no |
| `types.manage` | Change task types | yes | yes | no | no |
| `fields.manage` | Define extra fields | yes | yes | no | no |
| `invitations.manage` | Invite people; into a project only with `project.members` there | yes | yes | no | no |
| `members.manage` | Change roles, remove people (not owners) | yes | yes | no | no |
| `roles.manage` | Make and change own roles, never with more than one has oneself | yes | yes | no | no |
| `projects.manage_open` | Is manager in every open project | yes | yes | no | no |
| `projects.join` | Join a private project, with an audit entry | yes | yes | no | no |
| `imports.run` | Import from CSV or Jira | yes | yes | no | no |
| `workspace.export` | Export everything one can see | yes | yes | no | no |
| `webhooks.manage` | Webhooks for all open projects | yes | yes | no | no |
| `audit.read` | Read and export the audit log | yes | yes | no | no |
| `workspace.manage` | Name, address part, switches | yes | yes | no | no |
| `owners.manage` | Make or remove owners | yes | no | no | no |
| `workspace.delete` | Delete the workspace. An instance administrator can restore it for 30 days | yes | no | no | no |

"Switch" means that the workspace decides whether members may do this. It is on at the beginning.

## In a project

| Permission | Allows | Manager | Contributor | Commenter | Viewer |
|---|---|:-:|:-:|:-:|:-:|
| `project.read` | Read everything in the project | yes | yes | yes | yes |
| `comments.write` | Comment, change and delete own comments | yes | yes | yes | no |
| `files.write` | Upload, delete own uploads | yes | yes | yes | no |
| `tasks.create` | Create tasks | yes | yes | no | no |
| `tasks.edit` | Change, move, link | yes | yes | no | no |
| `tasks.delete` | Delete to the bin, restore | yes | yes | no | no |
| `comments.moderate` | Delete comments and files of others | yes | no | no | no |
| `tasks.purge` | Delete from the bin for good | yes | no | no | no |
| `project.export` | Export the project | yes | no | no | no |
| `project.members` | Who takes part with which role; open or private; default role | yes | no | no | no |
| `project.manage` | Name, statuses, fields, webhooks, archive | yes | no | no | no |
| `project.delete` | Delete the project, restore it | yes | no | no | no |

An archived project is read-only for everybody. A manager can bring it back.

## Who is what in a project

| Role in the workspace | Project open to the workspace | Private project |
|---|---|---|
| Owner | Manager | Only what they were given in the project |
| Admin | Manager | Only what they were given in the project |
| Member | The project's default role | Only what they were given in the project |
| Guest | Only what they were given in the project | Only what they were given in the project |

Who has a default role and one of their own gets what either allows. Owners and admins see that a private project exists, its name and its managers, and can join it. The project sees that they joined.

## Other kinds of access

| Name | Who |
|---|---|
| `public` | Anybody. Used only for signing in, invitations and set-up, always with a limit on attempts |
| `self` | A signed-in person, for their own account only |
| `device` | A phone fetching the text of one notification, with a key that can do nothing else |
| `instance` | An instance administrator: accounts, single sign-on, settings, state of the server. This role does **not** open any workspace. They can make a member of a workspace its owner, because otherwise a workspace whose only owner has left could never be managed again; all its owners and admins get a mail, and it stands in the audit log |
