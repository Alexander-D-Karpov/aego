//go:build !aego_runtime

package tiles

import "io/fs"

// AqueductImports contains the source maps distributed with the Tilemap2D example.
func AqueductImports() fs.FS {
	sub, err := fs.Sub(docFiles, "res/docs/try/Tilemap2D.assets/imports")
	if err != nil {
		panic(err)
	}
	return sub
}
