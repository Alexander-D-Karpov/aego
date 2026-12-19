package playground

import (
	"aego/app/assembly"
	"aego/engine/base"
	"aego/engine/module"
	"aego/modules/animation"
	"aego/modules/audio"
	"aego/modules/camera"
	"aego/modules/debug"
	"aego/modules/gameplay"
	inputmod "aego/modules/input"
	"aego/modules/noise"
	"aego/modules/particles"
	"aego/modules/physics"
	"aego/modules/render2d"
	"aego/modules/render3d"
	"aego/modules/savegame"
	"aego/modules/scripting"
	"aego/modules/spawn"
	"aego/modules/tiles"
	"aego/modules/tween"
	"aego/script/stdlib"
	"aego/script/vm"
)

func baseCatalog() assembly.Catalog {
	return assembly.Catalog{
		{ID: base.CoreID, New: func(assembly.Options) module.Module { return base.Core{} }},
		{ID: inputmod.ID, New: func(assembly.Options) module.Module { return inputmod.New() }},
		{ID: noise.ID, New: func(assembly.Options) module.Module { return noise.Module{} }},
		{ID: render2d.ID, New: func(assembly.Options) module.Module { return render2d.New() }},
		{ID: tiles.ID, New: func(assembly.Options) module.Module { return tiles.New() }},
		{ID: scripting.ID, New: func(o assembly.Options) module.Module {
			return scripting.New(stdlib.Options{Seed: o.Seed, Testing: o.Testing})
		}},
		{ID: physics.ID, New: func(assembly.Options) module.Module { return physics.New() }},
		{ID: debug.ID, New: func(assembly.Options) module.Module { return debug.New() }},
		{ID: tween.ID, Requires: []string{scripting.ID}, New: func(assembly.Options) module.Module { return tween.New() }},
		{ID: animation.ID, Requires: []string{scripting.ID}, New: func(assembly.Options) module.Module { return animation.New() }},
		{ID: camera.ID, Requires: []string{scripting.ID}, New: func(assembly.Options) module.Module { return camera.New() }},
		{ID: gameplay.ID, Requires: []string{physics.ID, scripting.ID}, New: func(assembly.Options) module.Module { return gameplay.New() }},
		{ID: render3d.ID, New: func(assembly.Options) module.Module { return render3d.New() }},
		{ID: spawn.ID, New: func(assembly.Options) module.Module { return spawn.New() }},
		{ID: savegame.ID, Requires: []string{scripting.ID, spawn.ID}, New: func(assembly.Options) module.Module { return savegame.New() }},
		{ID: particles.ID, Requires: []string{render2d.ID}, New: func(assembly.Options) module.Module { return particles.New() }},
		{ID: audio.ID, New: func(assembly.Options) module.Module { return audio.New() }},
	}
}

const (
	SandboxBudget = 2_000_000
	SandboxHeap   = 64 << 20
	SandboxNodes  = 10_000
)

func SandboxVM() vm.Options {
	return vm.Options{Budget: SandboxBudget, MaxHeap: SandboxHeap}
}
