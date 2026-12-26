package agent

import (
	"fmt"
	"io/fs"
	"path"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/format/dialogue/recording"
	"go.akarpov.ru/aego/format/locales"
	"go.akarpov.ru/aego/scene/mutate"
)

type recordingReport struct {
	interfaceSource
	CatalogRevision string             `json:"catalogRevision"`
	Text            string             `json:"text,omitempty"`
	Rows            []recording.Change `json:"rows,omitempty"`
}

func (s *Session) storySheet(a Args) (*Output, error)      { return s.recordingExchange(a, false) }
func (s *Session) storyRecordings(a Args) (*Output, error) { return s.recordingExchange(a, true) }

func (s *Session) recordingExchange(a Args, apply bool) (*Output, error) {
	v, err := s.interfaceSource(a.Str("file"), storyGraph)
	if err != nil {
		return nil, err
	}
	catalog, err := s.interfaceSource(a.Str("catalog"), ".aeloc")
	if err != nil {
		return nil, err
	}
	if apply && (v.Revision != a.Str("revision") || catalog.Revision != a.Str("catalogRevision")) {
		return nil, fmt.Errorf("dialogue or translation revision changed, export a fresh recording sheet")
	}
	table, err := locales.Parse(catalog.data)
	if err != nil {
		return nil, err
	}
	doc, err := dialogue.Parse(v.data, v.Path)
	if err != nil {
		return nil, err
	}
	root := doc.Source()
	rows, err := recording.Sheet(v.id, v.Path, root, doc.Graph(), table)
	if err != nil {
		return nil, err
	}
	rep := recordingReport{interfaceSource: v, CatalogRevision: catalog.Revision}
	ext := "." + a.Str("format")
	if !apply {
		data, err := recording.Encode(rows, ext)
		if err != nil {
			return nil, err
		}
		rep.Text = string(data)
		return &Output{Value: rep}, nil
	}
	returned, err := recording.Decode([]byte(a.Str("text")), ext)
	if err != nil {
		return nil, err
	}
	folder := a.Str("folder")
	if !fs.ValidPath(folder) || !strings.HasPrefix(folder, "assets/") || strings.ContainsAny(folder, ":\\") {
		return nil, fmt.Errorf("expected an indexed folder under assets/")
	}
	var files []recording.File
	s.Pipeline.Index().Each(func(e *asset.Entry) {
		if !e.Missing && e.Error == "" && e.Kind == asset.ArtAudio && path.Dir(e.Source) == folder && len(files) <= recording.MaxRows {
			files = append(files, recording.File{Name: path.Base(e.Source), Clip: e.ID})
		}
	})
	plan, err := recording.Preview(doc.Graph(), rows, returned, files)
	if err != nil {
		return nil, err
	}
	rep.Rows = plan.Changes
	out := &Output{Value: rep, DryRun: a.Bool("dry-run")}
	blocked := false
	for _, r := range plan.Changes {
		switch r.Status {
		case "add":
			out.Changes = append(out.Changes, mutate.Change{Op: "add", Node: r.LineID, Path: "takes." + r.Locale + "." + r.Take, After: r.File})
		case "extra", "unchanged":
		default:
			blocked = true
		}
	}
	if blocked {
		if !out.DryRun {
			return nil, fmt.Errorf("recording import has unresolved rows, use --dry-run to review them")
		}
		out.Notes = append(out.Notes, "Resolve all recording conflicts before applying.")
		return out, nil
	}
	if plan.Adds == 0 {
		return out, nil
	}
	updated, err := plan.Apply(root)
	if err != nil {
		return nil, err
	}
	after := aetext.Write(updated)
	if _, err = s.Pipeline.Preview(v.Path, after, s.sourceOverlay); err != nil {
		return nil, err
	}
	published, err := s.publishInterface(a, v, after, out)
	if err != nil {
		return nil, err
	}
	if current, ok := published.Value.(interfaceSource); ok {
		rep.interfaceSource = current
		published.Value = rep
	}
	return published, nil
}
