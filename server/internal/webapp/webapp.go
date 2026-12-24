// Package webapp is the built web app, put into the program.
package webapp

import (
	"embed"
	"io/fs"
)

// The folder is filled by deploy/Dockerfile and otherwise empty. Its .gitignore is there because embed wants a file.
//
//go:embed all:built
var built embed.FS

// Files has index.html at the top.
func Files() fs.FS {
	files, err := fs.Sub(built, "built")
	if err != nil {
		panic(err) // the folder is part of the program
	}
	return files
}
