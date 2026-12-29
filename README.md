# Taskpro

Task management that a company runs on its own server, with apps for the web, Android, iPhone, Windows and Mac.

**State:** early. Accounts, workspaces and backups work; projects and tasks are being built.

## See it run

You need [Go](https://go.dev/dl/) 1.27.5, [Node.js](https://nodejs.org) 24 or later, Git, and Docker, which must be running.

```
git clone https://github.com/KevinPanchal2444/taskpro
cd taskpro
go run ./tools/dev up
```

This starts the server with a PostgreSQL of its own and the web app on http://localhost:5173, with an invented workspace, and prints its sample account. The pages follow every change of the code. Ctrl+C stops and removes everything it started, also what you have changed. Projects and their boards are there; the task itself, lists and search are being built.

## Work on it

For the apps you also need [Flutter](https://docs.flutter.dev/install) 3.47.6.

```
git config core.hooksPath .githooks
```

| Command | Does |
|---|---|
| `go run ./tools/dev up` | Starts the example |
| `go run ./tools/dev check` | Runs all checks that need no network, except to fetch packages the first time. `check web` runs only those of one part: `repository`, `server`, `web` or `app` |
| `go run ./tools/dev holes` | Looks for known holes and for licences that are not allowed; needs a network |
| `go run ./tools/dev images` | Looks for known holes in the systems inside the images of Taskpro and PostgreSQL; needs Docker, a network and the image `taskpro:dev` |
| `go run ./tools/dev prove` | Breaks each check on purpose, in a copy, and shows that it refuses |

On Windows, stop the example before the check when the packages of the web app have changed, because it holds files that must be replaced.

The tests of the web app use a browser that is already there: Edge on Windows, Chrome elsewhere. On Linux, run `check web` apart from `check server`: Chrome drops its requests when Docker makes a network. `npm run storybook` in `web` shows its components.

Colours, sizes and times are changed in `design/tokens.json`, followed by `node design/tokens.mjs`.

[Apache License 2.0](LICENSE)
