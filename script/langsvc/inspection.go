package langsvc

import (
	"go.akarpov.ru/aego/script/ast"
	"go.akarpov.ru/aego/script/resolver"
	"go.akarpov.ru/aego/script/source"
	"go.akarpov.ru/aego/script/workspace"
)

// InspectionPath requires the same declaration at the cursor and the stopped instruction.
func InspectionPath(snap *workspace.Snapshot, file source.FileID, stopped, cursor uint32) string {
	if snap == nil || snap.Analysis == nil || snap.Files[file] == nil {
		return ""
	}
	f := snap.Files[file]
	id, stack := identAt(f, cursor)
	if id == nil {
		return ""
	}
	root := id
	path := id.Name
	if sel := selectorWith(stack, id); sel != nil {
		for expr, depth := sel.X, 0; ; depth++ {
			if depth >= 16 || len(path) > 256 {
				return ""
			}
			switch x := expr.(type) {
			case *ast.SelectorExpr:
				if x.Sel == nil {
					return ""
				}
				path = x.Sel.Name + "." + path
				expr = x.X
				continue
			case *ast.Ident:
				root = x
				path = x.Name + "." + path
			default:
				return ""
			}
			break
		}
	}
	if len(path) > 256 {
		return ""
	}
	decl := object(snap.Analysis, root)
	fn, script := enclosing(f, stopped)
	if decl == nil || fn == nil || fn.Body == nil {
		return ""
	}
	if decl.Kind == resolver.ObjField && script != nil {
		for _, field := range script.Vars {
			if decl.Ident == field.Name && len("self.")+len(path) <= 256 {
				return "self." + path
			}
		}
		return ""
	}
	if decl.Kind != resolver.ObjParam && decl.Kind != resolver.ObjVar {
		return ""
	}
	var visible []*ast.Ident
	for _, p := range fn.Params {
		visible = append(visible, p.Name)
	}
	locals(fn.Body.Stmts, stopped, &visible)
	for i := len(visible) - 1; i >= 0; i-- {
		if name := visible[i]; name != nil && name.Name == root.Name {
			if name == decl.Ident {
				return path
			}
			break
		}
	}
	return ""
}
