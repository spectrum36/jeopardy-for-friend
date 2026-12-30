package assets

import (
	"embed"
	"io/fs"
	"fmt"
)
//go:embed "frontend/public" "static"
var files embed.FS

var (
	Frontend = sub(files, "frontend/public")
	StaticFiles = sub(files, "static")
)

func sub(f embed.FS, dir string) fs.FS {
	s, err := fs.Sub(f, dir)
	if err != nil {
		panic(err)
	}
	err = fs.WalkDir(s, ".", func(path string, d fs.DirEntry, err error) error {
			if err != nil {
					return err
				}
			if d.IsDir() {
					fmt.Printf("[DIR]  %s\n", path)
				} else {
					fmt.Printf("[FILE] %s\n", path)
				}
			return nil
	})
	return s
}
