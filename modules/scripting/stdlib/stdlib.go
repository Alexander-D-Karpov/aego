package stdlib

import (
	"go.akarpov.ru/aego/script/bind"
	langstd "go.akarpov.ru/aego/script/stdlib"
)

const ModScene = "aego/scene"

func Install(r *bind.Registry, opt langstd.Options) {
	langstd.InstallBase(r, opt)
	installScene(r)
	if opt.Testing {
		langstd.InstallTesting(r)
	}
}
