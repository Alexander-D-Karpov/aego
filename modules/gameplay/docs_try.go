//go:build aego_try && !aego_runtime

package gameplay

import (
	"embed"
	"io/fs"

	"go.akarpov.ru/aego/engine/module"
)

//go:embed res/i18n
var translations embed.FS

func registerDocs(r *module.Registry) {
	if files, err := fs.Sub(translations, "res/i18n"); err == nil {
		r.Messages(files)
	}
}
