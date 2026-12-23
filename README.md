# Taskpro

Task management that a company runs on its own server, with apps for the web, Android, iPhone, Windows and Mac.

**State:** early. The technical questions are being tested; there is nothing to install yet.

## Work on it

You need [Go](https://go.dev/dl/), [Node.js](https://nodejs.org) 24 or later, [Flutter](https://docs.flutter.dev/install) 3.47.6, Git, and Docker, which the tests use for a real PostgreSQL. The first run downloads its image.

```
git config core.hooksPath .githooks
go run ./tools/dev check
```

On Windows, stop the development server before the check, because it holds files that the check replaces.

`npm --prefix web ci`, then `npm --prefix web run dev`, shows a clickable prototype of the web app on http://localhost:5173. Its people and tasks are invented and live only in the browser. `/phone` shows a message on a phone.

Colours, sizes and times are changed in `design/tokens.json`, followed by `node design/tokens.mjs`.

[Apache License 2.0](LICENSE)
