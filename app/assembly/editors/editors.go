package editors

import (
	"go.akarpov.ru/aego/app/assembly"
	"go.akarpov.ru/aego/modules/animation"
	animationeditor "go.akarpov.ru/aego/modules/animation/editor"
	"go.akarpov.ru/aego/modules/audio"
	audioeditor "go.akarpov.ru/aego/modules/audio/editor"
	"go.akarpov.ru/aego/modules/camera"
	cameraeditor "go.akarpov.ru/aego/modules/camera/editor"
	"go.akarpov.ru/aego/modules/debug"
	debugeditor "go.akarpov.ru/aego/modules/debug/editor"
	"go.akarpov.ru/aego/modules/gameplay"
	gameplayeditor "go.akarpov.ru/aego/modules/gameplay/editor"
	"go.akarpov.ru/aego/modules/gameui"
	gameuieditor "go.akarpov.ru/aego/modules/gameui/editor"
	inputmod "go.akarpov.ru/aego/modules/input"
	inputeditor "go.akarpov.ru/aego/modules/input/editor"
	"go.akarpov.ru/aego/modules/narrative"
	narrativeeditor "go.akarpov.ru/aego/modules/narrative/editor"
	"go.akarpov.ru/aego/modules/particles"
	particleseditor "go.akarpov.ru/aego/modules/particles/editor"
	"go.akarpov.ru/aego/modules/physics"
	physicseditor "go.akarpov.ru/aego/modules/physics/editor"
	"go.akarpov.ru/aego/modules/render2d"
	render2deditor "go.akarpov.ru/aego/modules/render2d/editor"
	"go.akarpov.ru/aego/modules/render3d"
	render3deditor "go.akarpov.ru/aego/modules/render3d/editor"
)

func With(c assembly.Catalog) assembly.Catalog {
	return c.
		With(animation.ID, animationeditor.Hook).
		With(inputmod.ID, inputeditor.Hook).
		With(particles.ID, particleseditor.Hook).
		With(render2d.ID, render2deditor.Hook).
		With(render3d.ID, render3deditor.Hook).
		With(physics.ID, physicseditor.Hook).
		With(camera.ID, cameraeditor.Hook).
		With(gameplay.ID, gameplayeditor.Hook).
		With(gameui.ID, gameuieditor.Hook).
		With(narrative.ID, narrativeeditor.Hook).
		With(audio.ID, audioeditor.Hook).
		With(debug.ID, debugeditor.Hook)
}
