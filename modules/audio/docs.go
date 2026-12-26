//go:build !aego_runtime && !aego_try

package audio

import (
	"embed"
	"io/fs"

	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/format/aetext"
)

//go:embed res/docs res/i18n
var docFiles embed.FS

func registerDocs(r *module.Registry) {
	if sub, err := fs.Sub(docFiles, "res/docs"); err == nil {
		r.DocsWithTrySection(sub, func(entry string) *aetext.Node {
			if entry == NameSource || entry == NameZone {
				return ExampleMixer()
			}
			return nil
		})
	}
	if sub, err := fs.Sub(docFiles, "res/i18n"); err == nil {
		r.Messages(sub)
	}
}
