package playcopy

import (
	"bytes"
	"strings"

	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/project"
)

// Only authoring inputs enter the temporary project. The isolated run imports its own artifacts; it cannot overwrite the editor's index or last-good data.
func Overlay(docs *document.Manager, p *project.Project, fixtures bool) map[string][]byte {
	out := make(map[string][]byte)
	for _, d := range docs.Scripts() {
		if d.Dirty() && (fixtures || !strings.HasPrefix(d.Path, "tests/")) {
			out[d.Path] = bytes.Clone(d.Code.Bytes())
		}
	}
	for _, d := range docs.AssetDocuments() {
		for _, s := range []*document.ScriptDocument{d.Source, d.Metadata} {
			if s != nil && s.Dirty() {
				out[s.Path] = bytes.Clone(s.Code.Bytes())
			}
		}
	}
	if len(out) == 0 {
		for _, d := range docs.Docs() {
			if (fixtures || d.IsPrefab()) && d.Dirty() {
				out[d.Path] = docs.Snapshot(d)
			}
		}
	}
	if len(out) == 0 && !fixtures {
		return nil
	}
	for _, d := range docs.Docs() {
		if d.Dirty() {
			out[d.Path] = docs.Snapshot(d)
		}
	}
	out[project.FileName] = p.Encode()
	return out
}
