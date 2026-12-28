package scriptlinks

import (
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/project/refs"
	"go.akarpov.ru/aego/script/langsvc"
	"go.akarpov.ru/aego/script/workspace"
)

func PrefabArgument(a langsvc.StringArgument) string {
	if !ids.PrefabPath(a.Value) {
		return ""
	}
	switch a.Index {
	case 0:
		folder, ok := a.Literal(1)
		if name := folder + "/" + a.Value; ok && ids.PrefabDirectory(folder) && ids.PrefabPath(name) {
			return name
		}
	case 2:
		return a.Value
	}
	return ""
}

func DynamicFolder(a langsvc.StringArgument) string {
	if a.Index == 1 && ids.PrefabDirectory(a.Value) {
		if _, literal := a.Literal(0); !literal {
			return a.Value + "/"
		}
	}
	return ""
}

func Collect(s *workspace.Snapshot, call pipeline.PrefabCall) []refs.ScriptLink {
	var links []refs.ScriptLink
	langsvc.HostStrings(s, call.Module, call.Function, func(a langsvc.StringArgument) {
		target := PrefabArgument(a)
		if DynamicFolder(a) != "" {
			target = a.Value
		}
		if target == "" {
			return
		}
		line, _ := s.Sources.LineCol(a.Span.File, a.Span.Start)
		links = append(links, refs.ScriptLink{File: s.Sources.Path(a.Span.File), Target: target, Folder: a.Index == 1, Offset: int(a.Span.Start) + 1, Line: line})
	})
	return links
}
