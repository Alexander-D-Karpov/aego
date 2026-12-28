package context

import (
	"go.akarpov.ru/aego/editor/core/agentdiagnostics"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/engine/problems"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/sceneio"
)

func (e *Editor) ImportChecks() problems.Source {
	return problems.Source{
		Revision: e.Pipeline.Revision,
		Append: func(dst []problems.Diagnostic) []problems.Diagnostic {
			for _, a := range e.Pipeline.Assets() {
				if a.ErrorCode != "" && a.Error != "" {
					dst = append(dst, problems.Diagnostic{Owner: a.Importer, Code: a.ErrorCode,
						Severity: problems.Error, BlocksPlay: true, Message: a.Error,
						Subject: problems.Subject{Kind: problems.SubjectAsset, Asset: a.ID, File: a.Path, ImportRevision: a.ImportRevision}})
				}
			}
			return dst
		},
	}
}

func (e *Editor) SceneChecks() problems.Source {
	return problems.Source{
		Revision: func() uint64 {
			h := uint64(14695981039346656037)
			for _, d := range e.Docs.Docs() {
				h = (h ^ uint64(d.ID)) * 1099511628211
				h = (h ^ d.Scene().Revision()) * 1099511628211
				h = (h ^ d.Scene().StructureRevision()) * 1099511628211
				h = (h ^ d.History.Version()) * 1099511628211
			}
			return h
		},
		Append: func(dst []problems.Diagnostic) []problems.Diagnostic {
			for _, d := range e.Docs.Docs() {
				dst = module.ValidateScene(d.Scene(), dst)
				dst = prefabChecks(d.Scene(), dst)
			}
			return dst
		},
	}
}

func prefabChecks(s *scene.Scene, dst []problems.Diagnostic) []problems.Diagnostic {
	for _, h := range s.PreOrder() {
		if !s.IsAlive(h) {
			continue
		}
		pi, ok := sceneio.InstanceOf(s, h)
		if !ok {
			continue
		}
		subject := problems.Subject{Kind: problems.SubjectNode, Scene: s, Node: s.ID(h)}
		switch {
		case pi.Missing:
			dst = append(dst, problems.Diagnostic{Owner: ProblemScene, Code: "PFB001", Severity: problems.Warning,
				Message: i18n.Tr("editor.context.h_prefab_short_is_missing", "{h}: prefab {short} is missing, the instance is kept as it is in the file", i18n.Str("h", s.Name(h)), i18n.Str("short", pi.Prefab.Short())),
				Subject: subject})
		case pi.Owner && !pi.Orphans.Empty():
			dst = append(dst, problems.Diagnostic{Owner: ProblemScene, Code: "PFB002", Severity: problems.Info,
				Message: i18n.Tr("editor.context.h_has_overrides_whose_target", "{h} has overrides whose target is gone from the prefab", i18n.Str("h", s.Name(h))),
				Subject: subject})
		}
	}
	return dst
}

func (e *Editor) pathOf(s *scene.Scene) string {
	if d := e.Docs.PlayDoc(); d != nil && d.Scene() == s {
		return d.Path
	}
	for _, d := range e.Docs.Docs() {
		if d.Scene() == s {
			return d.Path
		}
	}
	return ""
}

func (e *Editor) row(d *problems.Diagnostic) ScriptProblem {
	sub := &d.Subject
	path := sub.File
	if sub.Scene != nil {
		path = e.pathOf(sub.Scene)
	}
	return ScriptProblem{
		Category: d.Owner, Path: path, Asset: sub.Asset, ImportRevision: sub.ImportRevision, Field: sub.Field, Setting: sub.Setting, Line: sub.Line, Col: sub.Col, Node: sub.Node,
		Code: d.Code, Error: d.Severity == problems.Error, Block: d.BlocksPlay, Message: d.Message, Help: d.Help,
	}
}

func (p ScriptProblem) DiagnosticRow() agentdiagnostics.Row {
	r := agentdiagnostics.Row{Code: p.Code, File: p.Path, Line: p.Line, Column: p.Col, Message: p.Message, BlocksPlay: p.Block, Field: p.Field, Setting: p.Setting, ImportRevision: p.ImportRevision}
	if !p.Asset.IsZero() {
		r.Asset = p.Asset.String()
	}
	if !p.Node.IsZero() {
		r.Node = p.Node.String()
	}
	return r
}
