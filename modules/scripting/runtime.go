//go:build aego_runtime

package scripting

import "go.akarpov.ru/aego/engine/module"

const reflectFallback = false

func registerDev(*module.Registry) {}
