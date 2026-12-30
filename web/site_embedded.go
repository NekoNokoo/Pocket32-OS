//go:build embedded_ui

package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var bundle embed.FS

func Site() fs.FS {
	site, err := fs.Sub(bundle, "dist")
	if err != nil {
		panic(err)
	}
	return site
}
