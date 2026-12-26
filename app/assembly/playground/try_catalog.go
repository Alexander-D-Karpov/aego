//go:build !js || aego_editor

package playground

import (
	"go.akarpov.ru/aego/app/assembly"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/modules/gameui"
	inputmod "go.akarpov.ru/aego/modules/input"
	"go.akarpov.ru/aego/modules/scripting"
)

// Catalog adds authored screen support to native tools and the documentation runtime.
func Catalog() assembly.Catalog {
	return append(baseCatalog(), assembly.Entry{ID: gameui.ID, Requires: []string{inputmod.ID, scripting.ID}, New: func(assembly.Options) module.Module { return gameui.New() }})
}
