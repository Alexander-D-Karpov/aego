//go:build !js || aego_editor

package playground

import (
	"aego/app/assembly"
	"aego/engine/module"
	"aego/modules/gameui"
	inputmod "aego/modules/input"
	"aego/modules/narrative"
	"aego/modules/scripting"
)

// Catalog adds authored screen support to native tools and the documentation runtime.
func Catalog() assembly.Catalog {
	return append(baseCatalog(), assembly.Entry{ID: gameui.ID, Requires: []string{inputmod.ID, scripting.ID}, New: func(assembly.Options) module.Module { return gameui.New() }}, assembly.Entry{ID: narrative.ID, Requires: []string{scripting.ID}, New: func(assembly.Options) module.Module { return narrative.New() }})
}
