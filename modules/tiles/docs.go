//go:build !aego_runtime

package tiles

import (
	"embed"
	"io/fs"

	"aego/engine/module"
)

//go:embed res/docs
var docFiles embed.FS

func registerDocs(r *module.Registry) {
	if sub, err := fs.Sub(docFiles, "res/docs"); err == nil {
		r.Docs(sub)
	}
}

// AqueductImports contains the source maps distributed with the Tilemap2D example.
func AqueductImports() fs.FS {
	sub, err := fs.Sub(docFiles, "res/docs/try/Tilemap2D.assets/imports")
	if err != nil {
		panic(err)
	}
	return sub
}
