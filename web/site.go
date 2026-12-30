//go:build !embedded_ui

package web

import (
	"io/fs"
	"os"
)

func Site() fs.FS { return os.DirFS("web/dist") }
