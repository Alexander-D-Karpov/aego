package workspace

import (
	"go.akarpov.ru/aego/script/ast"
	"go.akarpov.ru/aego/script/parser"
	"go.akarpov.ru/aego/script/source"
)

// Test files are excluded from the running game's language snapshot.
func TestNames(file, pkg string, src []byte) map[int]string {
	sm := source.NewManager()
	f, _ := parser.ParseSource(sm, file, src)
	names := map[int]string{}
	if f == nil {
		return names
	}
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name == nil || fn.Coroutine || len(fn.Params) != 0 || fn.Result != nil || !IsTestName(fn.Name.Name) {
			continue
		}
		line, _ := sm.LineCol(f.ID, fn.Name.Sp.Start)
		if _, exists := names[line]; exists {
			names[line] = ""
		} else {
			names[line] = pkg + "." + fn.Name.Name
		}
	}
	return names
}
