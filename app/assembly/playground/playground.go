package playground

import (
	"go.akarpov.ru/aego/app/assembly"
	"go.akarpov.ru/aego/engine/base"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/modules/animation"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/modules/camera"
	"go.akarpov.ru/aego/modules/debug"
	"go.akarpov.ru/aego/modules/gameplay"
	inputmod "go.akarpov.ru/aego/modules/input"
	"go.akarpov.ru/aego/modules/noise"
	"go.akarpov.ru/aego/modules/particles"
	"go.akarpov.ru/aego/modules/physics"
	"go.akarpov.ru/aego/modules/render2d"
	"go.akarpov.ru/aego/modules/render3d"
	"go.akarpov.ru/aego/modules/savegame"
	"go.akarpov.ru/aego/modules/scripting"
	"go.akarpov.ru/aego/modules/spawn"
	"go.akarpov.ru/aego/modules/tiles"
	"go.akarpov.ru/aego/modules/tween"
	"go.akarpov.ru/aego/script/stdlib"
	"go.akarpov.ru/aego/script/vm"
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
