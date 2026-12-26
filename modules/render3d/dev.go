//go:build !aego_runtime && !js

package render3d

import (
	"go.akarpov.ru/aego/asset/importers/obj"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/engine/module"
)

func registerDev(r *module.Registry) {
	r.Dev(func(imps *pipeline.ImporterRegistry, _ *pipeline.DevEnv) error {
		return imps.Register(obj.New())
	})
}
