//go:build !aego_runtime && !js

package scripting

import (
	scriptImporter "go.akarpov.ru/aego/asset/importers/script"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/script/workspace"
)

const reflectFallback = true

func registerDev(r *module.Registry) {
	registerDocs(r)
	r.Dev(func(imps *pipeline.ImporterRegistry, env *pipeline.DevEnv) error {
		var ws *workspace.Workspace
		if env != nil {
			ws, _ = env.Workspace.(*workspace.Workspace)
		}
		return imps.Register(scriptImporter.New(ws))
	})
}
