# Contributing

Changes from others are not taken yet. Bug reports and ideas are welcome as issues; holes in the security go [another way](SECURITY.md).

Before each commit, `go run ./tools/dev check` must pass. The pipeline runs it again, together with `go run ./tools/dev holes`.

- **Order of the parts.** On the server a lower part never uses a higher one, and SQL stands only in a few folders; `tools/dev/imports.go` lists both. In the web app a feature uses another one only through its `index.ts`.
- **Made files** begin with a line that says so. Change their source instead.
- **New packages** need a reason and one of the licences in `tools/dev/licences.go`. Versions are fixed and at least 7 days old, unless a newer one closes a hole.
- **A new check** gets a fault in `tools/dev/prove.go` that it must refuse.
- **The versions of the Go linters** stand in `tools/checks/go.mod`.
