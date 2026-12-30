//go:build !aego_runtime && (!js || aego_scenario)

package dataasset

import (
	"go.akarpov.ru/aego/asset/importers/datafile"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/engine/module"
)

func registerDev(r *module.Registry) {
	r.Dev(func(imps *pipeline.ImporterRegistry, _ *pipeline.DevEnv) error {
		if err := imps.Register(datafile.NewData()); err != nil {
			return err
		}
		return imps.Register(datafile.NewTable())
	})
}
