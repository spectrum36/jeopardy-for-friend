package assets

import (
	"embed"
	"io/fs"
)

var files embed.FS

var (
	HtmlFiles = sub(files, "html")
	StaticFiles = sub(files, "static")
)

func sub(f embed.FS, dir string) fs.FS {
	s, err := fs.Sub(f, dir)
	if err != nil {
		panic(err)
	}

	return s
}
