//go:build !aego_runtime

package noise

import (
	"embed"
	"io/fs"

	"aego/engine/module"
)

//go:embed res/docs
var docs embed.FS

func registerDocs(r *module.Registry) {
	sub, _ := fs.Sub(docs, "res/docs")
	r.Docs(sub)
}
