//go:build !aego_runtime && js

package scripting

import "go.akarpov.ru/aego/engine/module"

const reflectFallback = true

func registerDev(r *module.Registry) {
	registerDocs(r)
}
