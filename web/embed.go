// Package web embeds the static UI into the Go binary, so deployment is a
// single file with no separate frontend server.
package web

import (
	"embed"
	"io/fs"
)

//go:embed static
var files embed.FS

// FS returns the UI files rooted at static/.
func FS() fs.FS {
	sub, err := fs.Sub(files, "static")
	if err != nil {
		panic(err) // only possible if the embed directive above is wrong
	}
	return sub
}
