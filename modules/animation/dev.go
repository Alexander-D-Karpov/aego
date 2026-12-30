//go:build !aego_runtime && (!js || aego_scenario)

package animation

import (
	"go.akarpov.ru/aego/asset/importers/animclip"
	"go.akarpov.ru/aego/asset/importers/animctrl"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/engine/module"
)

func registerDev(r *module.Registry) {
	r.Dev(func(imps *pipeline.ImporterRegistry, _ *pipeline.DevEnv) error {
		if err := imps.Register(animclip.New()); err != nil {
			return err
		}
		return imps.Register(animctrl.New())
	})
}
