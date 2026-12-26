//go:build aego_try && !aego_runtime

package scripting

import "go.akarpov.ru/aego/engine/module"

func registerDocs(*module.Registry) {}
