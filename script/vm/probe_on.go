//go:build (!aego_runtime || aego_scriptdebug) && !aego_playground && !aego_try

package vm

import "go.akarpov.ru/aego/script/bytecode"

const probesEnabled = true

type debugLayouts struct {
	linked    map[string]*bytecode.StructDef
	hostNames []string
}

func (mod *Module) bindLayouts(structs map[string]*bytecode.StructDef) {
	mod.linked = nil
	for _, fn := range mod.Funcs {
		if fn.src.Symbols != nil {
			mod.linked = structs
			break
		}
	}
}

func (mod *Module) importedLayout(name string) *bytecode.StructDef {
	return mod.linked[name]
}

func (mod *Module) profileHost(i int) string {
	if mod.hostNames == nil {
		mod.hostNames = make([]string, len(mod.src.Imports))
	}
	if mod.hostNames[i] == "" {
		imp := mod.src.Imports[i]
		mod.hostNames[i] = imp.Module + "." + imp.Name
	}
	return mod.hostNames[i]
}
