<div align="center">

<img src="web/public/sign.svg" alt="" width="72" height="72">

# Taskpro

**Task management that a company runs on its own server.**

Boards, lists, a calendar, files and search for the whole team. The data stays on your machine.

[![check](https://github.com/KevinPanchal2444/taskpro/actions/workflows/check.yaml/badge.svg?branch=main)](https://github.com/KevinPanchal2444/taskpro/actions/workflows/check.yaml)
[![License: Apache 2.0](https://img.shields.io/badge/license-Apache_2.0-0b5a64)](LICENSE)

[Try it](#try-it) · [What it does](#what-it-does) · [Run it on a server](#run-it-on-a-server) · [Develop](#develop) · [Security](SECURITY.md)

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/board-dark.png">
  <img src="docs/images/board-light.png" alt="The board of the project Operations, with cards in the columns To do, In progress and Done" width="100%">
</picture>

</div>

> [!NOTE]
> **Taskpro is early, and there is no release yet.** The server and the web app work and can be tried today. The apps for Android, iPhone, Windows and Mac are still to come. Do not keep real data in it yet.

## Try it

You need [Go](https://go.dev/dl/) 1.27.5, [Node.js](https://nodejs.org) 24 or later, Git, and Docker, which must be running.

```sh
git clone https://github.com/KevinPanchal2444/taskpro
cd taskpro
go run ./tools/dev up
```

Open http://localhost:5173 and sign in with the sample account that the command prints. You get an invented workspace with projects and tasks, on a PostgreSQL of its own. The first start takes some minutes, because it fetches packages.

Ctrl+C stops everything and removes it, also what you have changed.

## What it does

<table>
<tr>
<td width="50%">
<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/task-dark.png">
  <img src="docs/images/task-light.png" alt="A task with its status, assignee, due date, priority, labels and description">
</picture>
<p align="center"><b>A task</b>, with everything about it on one page</p>
</td>
<td width="50%">
<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/my-work-dark.png">
  <img src="docs/images/my-work-light.png" alt="My work, with tasks grouped into Overdue, Later and No date">
</picture>
<p align="center"><b>My work</b>, from all projects, grouped by when it is due</p>
</td>
</tr>
</table>

- **Board, list and calendar.** Each project has its own statuses, and all three views share the same filters. A filter can be saved and shared.
- **Tasks.** Subtasks, links between tasks, labels, priorities, dates, comments, files and a full history. Texts take Markdown.
- **Types and extra fields** of your own, such as a fault with its place and its cost.
- **Many at once.** Change many tasks together, or put them into the bin. A task moves to another project together with its subtasks.
- **Inbox.** It says who has mentioned you or assigned a task to you, and what is due. What you have not read after ten minutes comes by mail, if you wish.
- **Live.** Changes of others appear without loading the page again. If two people edit the same text, you see both versions and choose.
- **Search.** In titles, descriptions and comments, from anywhere with Ctrl+K.
- **Keyboard.** Single keys create, open, move and change tasks.
- **People and rights.** Workspace and project roles, guests, and private projects. [Who may do what](docs/admin/en/permissions.md)
- **Roles of your own, and an audit log** that tells who changed what, and from where. [How both work](docs/admin/en/roles.md)
- **Second step.** Signing in can ask for a code from an authenticator app too, with recovery codes for a lost phone. [How it works](docs/admin/en/security.md#second-step)
- **Administration** in the browser: what needs somebody and what to do, accounts, workspaces, failed jobs and a security log. [What one can do there](docs/admin/en/administration.md)
- **Single sign-on** with OpenID Connect. [How to connect it](docs/admin/en/sign-in.md). It is tested with Keycloak. Nobody has tried it with Entra ID, Google or Okta yet.
- **Scripts and webhooks.** Whatever the web app does, a script can do too, and Taskpro tells other programs what happens. [How it works](docs/admin/en/automation.md)
- **Moving in and out.** From a CSV table or [Jira Data Center](docs/admin/en/import.md), with a check before anything is written. [Everything can be taken out again](docs/admin/en/export.md) as a ZIP file in open formats.
- **A bin.** Deleted tasks can be restored for 30 days.
- **For everybody.** Every page works with the keyboard alone, at 400% zoom and with letters of twice the size. Nobody who uses a screen reader every day has tried it yet.
- **Light and dark**, and the web app can be installed like a program.

## Run it on a server

There is nothing to download yet. The installers for [Linux](deploy/install.sh) and, for trying it out or a very small team, [Windows](deploy/install.ps1) are written. They need a program file that will come with the first release. This is what they set up with Docker Compose:

```mermaid
flowchart LR
  browser([Browser]) -->|HTTPS| server
  subgraph own [Your machine]
    server["<b>server</b><br>web app and API"] --> db[("<b>db</b><br>PostgreSQL 18")]
    server --> files[("Uploaded files")]
    backup["<b>backup</b><br>every night"] --> db
    backup --> files
    backup --> folder[/"Folder backups"/]
  end
```

Only `server` can be reached from outside. The guide for administrators:

| Page | Answers |
|---|---|
| [Trying it with a team](docs/pilot/en/README.md) | The whole way of a trial, from installing to taking everything out again |
| [Backup, restore, update](docs/admin/en/backup.md) | How to get everything back, and how backups are tested and encrypted |
| [Moving from another tool](docs/admin/en/import.md) | How to bring tasks in from a table, from an export or from Jira Data Center |
| [Taking everything out](docs/admin/en/export.md) | What an export holds, how its files are written, and how it comes in again |
| [Settings](docs/admin/en/settings.md) | Every line that `taskpro.env` can hold |
| [Administration in the browser](docs/admin/en/administration.md) | How to find out what is wrong, and look after accounts and workspaces |
| [Single sign-on](docs/admin/en/sign-in.md) | How people sign in with Entra ID, Google Workspace, Okta or Keycloak |
| [Scripts and webhooks](docs/admin/en/automation.md) | How other programs use Taskpro, and how they hear what happens |
| [Uploaded files](docs/admin/en/files.md) | How to keep files in an S3 storage instead |
| [Behind a proxy](docs/admin/en/proxy.md) | How to use nginx, Caddy or Traefik in front, or a certificate of your own |
| [Watching the server](docs/admin/en/watching.md) | Whether everything is all right: `taskpro doctor`, metrics and alerts |
| [Permissions](docs/admin/en/permissions.md) | Which role may do what |
| [Roles and the audit log](docs/admin/en/roles.md) | How to make roles of your own, see why somebody may do something, and keep a copy of the audit log |
| [Personal data](docs/admin/en/privacy.md) | What is stored about people and for how long, how they get a copy, and what goes when an account is deleted |
| [Security rules](docs/admin/en/security.md) | What is checked, and how guessing passwords is stopped |

Nobody from outside has tested the security yet. Our own comparison with OWASP's standard is [here](docs/security/asvs-level-1.md). Please report holes [in private](SECURITY.md).

## Develop

| Folder | Holds |
|---|---|
| [`server`](server) | The server, in Go, with PostgreSQL |
| [`web`](web) | The web app, in TypeScript with React |
| [`app`](app) | The start of the apps for phones and desktops, in Flutter |
| [`relay`](relay) | The service that wakes phones, without seeing any text |
| [`api`](api) | The description of the API, in OpenAPI |
| [`design`](design) | Colours, sizes, icons and typeface |
| [`deploy`](deploy) | The image, the installers and the alerts |
| [`docs`](docs) | The guides for administrators and for a trial, and the security standard |
| [`tools/dev`](tools/dev) | The commands below |

[How Taskpro is built](ARCHITECTURE.md) explains the parts, the way of one change through them, and the hard places.

For the apps you also need [Flutter](https://docs.flutter.dev/install) 3.47.6. Switch on the check of commit messages once:

```sh
git config core.hooksPath .githooks
```

The other commands follow `go run ./tools/dev`, for example `go run ./tools/dev check`:

| Command | Does |
|---|---|
| `up` | Starts the example. The pages follow every change of the code |
| `check` | Runs all checks that need no network, except to fetch packages the first time. `check web` runs only those of one part: `repository`, `server`, `web` or `app` |
| `gen` | Makes the generated files again, such as the API description and the types of the web app |
| `holes` | Looks for known holes and for licences that are not allowed; needs a network |
| `images` | Looks for known holes in the systems inside the images of Taskpro and PostgreSQL; needs Docker, a network and the image `taskpro:dev` |
| `prove` | Breaks each check on purpose, in a copy, and shows that it refuses |

`npm run storybook` in `web` shows the components of the web app.

Colours, sizes and times are changed in `design/tokens.json`, followed by `node design/tokens.mjs`.

<details>
<summary><b>If a check fails for no clear reason</b></summary>

- **Windows:** stop the example before the check when the packages of the web app have changed, because it holds files that must be replaced.
- **Linux:** run `check web` apart from `check server`. Chrome drops its requests when Docker makes a network.
- **Browser:** the tests of the web app use one that is already there: Edge on Windows, Chrome elsewhere.

</details>

## Contributing

Bug reports and ideas are welcome as [issues](https://github.com/KevinPanchal2444/taskpro/issues). Changes from others are not taken yet. [Contributing](CONTRIBUTING.md) has the rules of the code.

## License

[Apache License 2.0](LICENSE). The icons, the typeface and the list of common passwords have licences of their own, named in [NOTICE](NOTICE).
