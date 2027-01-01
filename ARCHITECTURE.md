# How Taskpro is built

For somebody who wants to change the code. It says what the parts are, how one change travels through them, and which places are hard. How to start and check everything is in the [README](README.md#develop); the rules for changes are in [CONTRIBUTING](CONTRIBUTING.md).

## The parts

One program, `taskpro`, holds the API, the background jobs and the built web app. It needs PostgreSQL, and a folder or an S3-compatible storage for files. There is no other service to run: no cache and no message queue.

```text
browser ── HTTPS ──> taskpro ──> PostgreSQL    everything but the contents of files
                        └──────> folder or S3  the contents of files
```

`relay` is a separate small program that wakes phones. `app` is the start of the apps. Neither shares code with the server.

### Server

The packages in `server/internal` stand in layers. Each uses only what is above it in this table, and `tools/dev/imports.go` refuses anything else.

| Layer | Does |
|---|---|
| `access` | Knows the permissions and what each endpoint needs (`permissions.json`) |
| `crypto` | The only one that handles keys |
| `db` | Migrations, connections, and nearly all SQL (`queries`) |
| `feed` | Gives every change a number and tells clients about it |
| Features: `tasks`, `projects`, `workspaces`, `identity`, `files`, `filter`, `imports`, `exports` and others | What people do. They know nothing of HTTP. Helpers such as `mail`, `storage` and `outbound`, which asks other servers, stand here too |
| `jobs` | Mails, previews, who is told of a change, reminders, imports and exports, and what is removed at night |
| `http` | Routes, limits, and turning errors into answers |
| `app` | Reads the settings and puts everything together |

### Web app

| Folder in `web/src` | Holds |
|---|---|
| `routes` | One file for each page |
| `features` | The parts of the pages. One feature uses another only through its `index.ts` |
| `api` | Asking the server (`ask.ts`), what is loaded (`queries.ts`), and keeping it up to date (`live`) |
| `editor` | Reading and writing texts in Markdown |
| `ui` | Buttons, dialogs, menus and other components without knowledge of tasks |
| `i18n` | All texts, in `en.json`, with a note for translators in `notes.json` |

### Files that are made

Change the source, then run `go run ./tools/dev gen`. It needs Docker.

| Source | What is made from it |
|---|---|
| `server/internal/access` | The page about permissions for administrators |
| `server/internal/db/migrations` | `db/schema.sql` |
| `server/internal/db/queries` | Go functions in `db/gen` |
| The endpoints in `server/internal/http` | `api/openapi.json`, and from that the types in `web/src/api/gen` |

## The way of one change

Somebody sets the priority of a task to "Urgent".

1. **The page shows it at once.** `useChangeTask` in `web/src/features/tasks` calls `useOwn`, which changes the task in everything that is loaded and then sends `PATCH …/tasks/{id}`. The request holds the new value and `base_version`, the version that the person had before them.
2. **The server lets the request in.** `http/admit.go` checks size, session and limits before anything is read from the workspace.
3. **A transaction begins as this person.** `endpointAsking` in `http/endpoint.go` opens it with `db.Change`, which tells PostgreSQL who is asking and in which workspace. The permission is checked inside the same transaction.
4. **The feature does the work.** `tasks.Update` locks the task and compares. If somebody else has changed the same field since `base_version`, it answers with a conflict; if they changed another field, both changes stay. It gives back an event.
5. **The event gets its number.** `feed.Add` writes it at the end of the transaction. An endpoint that changes something without an event is taken back, because nobody would ever hear of it.
6. **After the commit the others are told.** Every open page holds a connection to `/stream`. The server sends only the newest number there. The page then asks `/changes` for the events after the last number that it knows.
7. **Each page works them in.** `Live` in `web/src/api/live/live.ts` changes the lists that are loaded, and fetches a task again only if the events do not say enough.
8. **The first page gets its answer.** The task with its new version takes the place of what was shown in step 1. If the server refused, the old value comes back with the reason.

## What always holds

- **Rights are checked twice.** The server asks for the permission, and rules in PostgreSQL (row-level security) hide what a person may not see, even if a query forgets to. The server never connects as the owner of the database.
- **What somebody may not see does not exist for them.** The answer is 404, not 403. 403 is only for things that they see but may not change.
- **A number means everything before it.** Whoever has seen event 100 has seen all earlier ones that they may see.
- **Jobs are queued in the transaction of their cause,** with `Tx.Queue`. If the change is taken back, no mail is sent.
- **A migration that was released never changes.** A new one is added.

## The hard places

**The order of locks.** Two changes that lock the same things in different orders block each other. The order is: project, then task, then the counter of the workspace. The counter comes last because every other change of the workspace waits for it until the commit. So nothing slow belongs after `feed.Add`. `tasks/many.go` shows how several projects are locked.

**Live updates (`web/src/api/live/live.ts`).** Answers, events and one's own unsaved changes arrive in any order. The class decides which copy of a task is newer, and holds back events for a task whose change is still on its way. Read `live.test.ts` first. It makes hundreds of random changes with slow answers and lost connections, and each run has a number with which it can be repeated.

**One's own quick changes (`web/src/features/tasks/useOwn.ts`).** A second change can come before the first is answered, or before the answer is drawn. It must begin from the right version, or a person loses against themselves.

**Filters exist twice.** The server turns a filter into SQL (`server/internal/filter`), and the browser decides whether a changed task still belongs in a list (`web/src/api/live/filter.ts`). Both must agree. `testdata/filters.json` holds examples that both are tested with, so a new condition begins there.

**Imports (`server/internal/imports`).** They take hours, and the server can stop at any moment. So an import notes what it has written in the same transaction as the task itself, and goes on from there without doubles. What the other side says is never trusted: `TestPreparedArchives` and the pretended Jira of the tests send what an attacker would.

**Texts in Markdown (`web/src/editor`).** The editor shows a document, and the server stores Markdown. An untouched text stays letter for letter, and a changed one must mean the same to every other reader of Markdown. The tests named `chance` try that with thousands of made-up texts.

**The place of a task on the board (`tasks/rank.go`).** It is a text between the texts of its two neighbours, so that moving one task changes only that one. Such a text must never end in `0`: test data that breaks this can make the calculation run without end.

**Rights in the database.** The rules stand in the migrations. `db/testdata/access.txt` lists every one of them, so a change of rights always shows in the review.

**The size of a page.** No page may load more than 200,000 bytes of compressed script, and some are close to it. Dialogs come when they are opened (`useDialog`), and texts that a page does not need at first stand in groups (`i18n/groups.ts`).

## Adding an endpoint

1. Write the SQL in `db/queries` and run `gen`.
2. Write what it does in a feature. If it changes something, it gives back an event from `feed/events.go`.
3. Declare it in `http` with `read`, `change` or `create`, and add its permission to `access/permissions.json`.
4. Run `gen` again, so that the web app knows it.
5. Run the tests. Some of them ask for an example of every endpoint: `TestEveryEndpointAsEveryPerson` tries it with every kind of person, and `TestEveryChangeSendsItsEvents` looks at its events.
6. If open pages must learn of the change, `#staleBy` in `live.ts` says what is loaded again.

## Tests

| Kind | Where | Needs |
|---|---|---|
| Server, with a real PostgreSQL | `*_db_test.go` | Docker |
| Server, without a database | the other `*_test.go` | – |
| Web, only logic | `web/src/**/*.test.ts` | – |
| Web, components in a browser | `*.browser.test.tsx` | Edge or Chrome |
| Everything together, as a person uses it | `web/e2e` | Docker, Go, and Edge or Chrome |

One test of the last kind, in `web`: `npx vitest run --project e2e e2e/links.test.ts`. The full check also runs at GitHub for `main`, for branches whose names begin with `p` and a digit, and for pull requests; every night it runs with Firefox, WebKit and much data too.
