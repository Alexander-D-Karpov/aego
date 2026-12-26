//go:build !aego_runtime && !aego_try

package render2d

import (
	"io/fs"

	"go.akarpov.ru/aego/engine/module"
)

func registerDocs(r *module.Registry) {
	if sub, err := fs.Sub(docFiles, "res/docs"); err == nil {
		r.Docs(sub)
	}
}
