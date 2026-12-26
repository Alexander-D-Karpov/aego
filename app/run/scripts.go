package run

import (
	"go.akarpov.ru/aego/app"
	"go.akarpov.ru/aego/app/assembly"
	"go.akarpov.ru/aego/app/assembly/builtin"
	"go.akarpov.ru/aego/asset/pipeline"
	scriptsystems "go.akarpov.ru/aego/modules/scripting/systems"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/script/bind"
	"go.akarpov.ru/aego/script/workspace"
	"go.akarpov.ru/aego/sdk"
)

func DefaultImporters() (*pipeline.ImporterRegistry, error) {
	return Importers(nil)
}

func Importers(ws *workspace.Workspace) (*pipeline.ImporterRegistry, error) {
	types, err := assembly.NewTypes()
	if err != nil {
		return nil, err
	}
	man, err := builtin.Default().Load(types, bind.New(), assembly.Options{})
	if err != nil {
		return nil, err
	}
	return app.DevImporters(ws, man)
}

func ScriptBindings(p *project.Project, opt assembly.Options, mods ...sdk.Module) (*bind.Registry, error) {
	types, err := assembly.NewTypes()
	if err != nil {
		return nil, err
	}
	reg := bind.New()
	if _, err := builtin.Default().Load(types, reg, opt, sdk.AdaptAll(mods)...); err != nil {
		return nil, err
	}
	if err := types.Schema().Freeze(); err != nil {
		return nil, err
	}
	return reg, scriptsystems.Freeze(reg, types.Schema())
}
