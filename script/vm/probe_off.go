//go:build (aego_runtime && !aego_scriptdebug) || aego_playground || aego_try

package vm

import "go.akarpov.ru/aego/script/bytecode"

const probesEnabled = false

type debugLayouts struct{}

func (*Module) bindLayouts(map[string]*bytecode.StructDef) {}
func (*Module) importedLayout(string) *bytecode.StructDef  { return nil }

func (*Module) profileHost(int) string { return "" }
