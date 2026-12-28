package langsvc

import (
	"go.akarpov.ru/aego/script/ast"
	"go.akarpov.ru/aego/script/checker"
	"go.akarpov.ru/aego/script/source"
	"go.akarpov.ru/aego/script/token"
	"go.akarpov.ru/aego/script/workspace"
)

// StringArgument identifies a literal in a resolved host call, including renamed imports.
type StringArgument struct {
	Module, Function string
	Index            int
	Value            string
	Span             source.Span
	call             *ast.CallExpr
}

func HostStringAt(snap *workspace.Snapshot, file source.FileID, off uint32) (StringArgument, bool) {
	var arg StringArgument
	if snap == nil || snap.Analysis == nil || snap.Files[file] == nil {
		return arg, false
	}
	pathTo(snap.Files[file], off, nil, func(n ast.Node, stack []ast.Node) {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.String || len(stack) == 0 || off >= lit.Sp.End {
			return
		}
		call, ok := stack[len(stack)-1].(*ast.CallExpr)
		if !ok {
			return
		}
		target := snap.Analysis.Calls[call]
		if target == nil || target.Kind != checker.CallHost {
			return
		}
		for i, a := range call.Args {
			if a == lit {
				arg = StringArgument{Module: target.Module, Function: target.Name, Index: i, Value: lit.Str, Span: lit.Sp, call: call}
				return
			}
		}
	})
	return arg, arg.Module != ""
}

// Literal returns another string literal from the same resolved call.
func (a StringArgument) Literal(index int) (string, bool) {
	if a.call == nil || index < 0 || index >= len(a.call.Args) {
		return "", false
	}
	lit, ok := a.call.Args[index].(*ast.BasicLit)
	if !ok || lit.Kind != token.String {
		return "", false
	}
	return lit.Str, true
}

func HostStrings(snap *workspace.Snapshot, module, function string, visit func(StringArgument)) {
	if snap == nil || snap.Analysis == nil {
		return
	}
	for call, target := range snap.Analysis.Calls {
		if target == nil || target.Kind != checker.CallHost || target.Module != module || target.Name != function {
			continue
		}
		for index, expr := range call.Args {
			if lit, ok := expr.(*ast.BasicLit); ok && lit.Kind == token.String {
				visit(StringArgument{Module: module, Function: function, Index: index, Value: lit.Str, Span: lit.Sp, call: call})
			}
		}
	}
}
