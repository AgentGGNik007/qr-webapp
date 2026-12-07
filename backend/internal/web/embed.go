package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Frontend ist der eingebettete Vite-Build.
func Frontend() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}
