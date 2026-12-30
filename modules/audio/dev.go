//go:build !aego_runtime && (!js || aego_scenario)

package audio

import (
	audioimp "go.akarpov.ru/aego/asset/importers/audio"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/engine/module"
)

func registerDev(r *module.Registry) {
	r.Dev(func(imps *pipeline.ImporterRegistry, _ *pipeline.DevEnv) error {
		return imps.Register(audioimp.New())
	})
}
