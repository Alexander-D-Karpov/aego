//go:build !aego_editor

package native

import "go.akarpov.ru/aego/sdk"

func registerEditor(*sdk.Registry, *Module) {}
