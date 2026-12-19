//go:build aego_try && !aego_runtime

package scripting

import "aego/engine/module"

func registerDocs(*module.Registry) {}
