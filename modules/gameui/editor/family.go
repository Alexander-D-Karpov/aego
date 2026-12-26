package editor

import (
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/assetops"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/editor/ext"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/fontpack"
	"go.akarpov.ru/aego/modules/gameui"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

const familyHandler = gameui.ID + ".family"

func faces(ed *context.Editor) ([]string, []string) {
	var names, refs []string
	if ed.Pipeline != nil {
		for _, a := range ed.Pipeline.Assets() {
			ext := strings.ToLower(path.Ext(a.Path))
			if a.Kind == asset.ArtFont && (ext == ".ttf" || ext == ".otf") && a.Error == "" {
				names = append(names, a.Path)
				refs = append(refs, a.ID.String())
			}
		}
	}
	return names, refs
}

func familyData(p fontpack.Profile) ([]byte, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	b, err := json.MarshalIndent(p, "", "  ")
	return append(b, '\n'), err
}

func registerFamily(r *ext.Registry) error {
	ed := r.Editor()
	title := i18n.Tr("editor.gameui.new_family", "Font family (.aefamily)…")
	ask := func(dir string) error {
		docs := ed.Docs
		if docs == nil || docs.InPlay() || ed.CreateAsset == nil {
			return fmt.Errorf("%s", i18n.Tr("editor.gameui.need_project", "Open a project in edit mode first."))
		}
		names, refs := faces(ed)
		if len(names) == 0 {
			return fmt.Errorf("%s", i18n.Tr("editor.gameui.add_font", "First import a TTF or OTF in Assets."))
		}
		ed.Ask(context.Question{
			Title: title, Fields: []string{i18n.Tr("editor.art.source_path", "Source path"), i18n.Tr("editor.gameui.face", "Typeface")}, Choices: [][]string{nil, names},
			Values:  []string{assetops.UniqueFile(ed, dir, "family", ".aefamily"), names[0]},
			Buttons: []string{i18n.Tr("editor.art.create", "Create"), i18n.Tr("editor.art.cancel", "Cancel")},
			Submit: func(v []string) {
				if len(v) != 2 || docs != ed.Docs || docs.InPlay() {
					return
				}
				i := slices.Index(names, v[1])
				if i < 0 || path.Ext(v[0]) != ".aefamily" {
					ed.Notify(context.LevelError, i18n.Tr("editor.gameui.family_path", "Choose a face and a path ending in .aefamily."))
					return
				}
				b, err := familyData(fontpack.Profile{Version: 1, Size: 24, Weight: 400, Samples: "Aego 123", Faces: []fontpack.Member{{Asset: refs[i], Weight: 400}}})
				if err == nil {
					var id ids.AssetID
					id, err = ed.CreateAsset(v[0], b)
					if err == nil {
						_, err = ed.OpenAsset(id)
					}
				}
				if err != nil {
					ed.Notify(context.LevelError, err.Error())
				}
			}})
		return nil
	}
	if err := r.CreateAction(context.CreateAction{Key: familyHandler, Name: title, Category: "Files", Icon: "file.family", RunInFolder: ask, Run: func(ids.NodeID) error { return ask(ed.AssetCreateDirectory("assets")) }}); err != nil {
		return err
	}
	return r.DocumentHandler(document.Handler{
		ID: familyHandler, Name: i18n.T("editor.gameui.family", "Font family"), Icon: "file.family",
		Kinds: []asset.ArtifactKind{asset.ArtFont}, Extensions: []string{".aefamily"}, SourceExtensionsOnly: true, TextSource: true,
		Capabilities: document.View | document.EditSource | document.RevealSource | document.EditMetadata | document.Preview,
		Open: func(d *document.AssetDocument) error {
			if d.Source == nil {
				return r.DocumentInspector()(d)
			}
			d.Source.ExplicitSave = true
			d.Source.ValidateSave = func(b []byte) error { _, err := fontpack.ParseProfile(b); return err }
			ed.BindSourceJournal(d)
			return r.DocumentView(func(doc *document.AssetDocument) func(*services.Frame, mathx.Rect) {
				v := &familyView{ed: ed, d: doc}
				closeView := doc.Binding.Close
				doc.Binding.Close = func() {
					v.preview.Close()
					if closeView != nil {
						closeView()
					}
				}
				return v.draw
			})(d)
		},
	})
}

type familyView struct {
	ed             *context.Editor
	d              *document.AssetDocument
	preview        gameui.FontPreview
	rev, assets    uint64
	loaded         bool
	profile        fontpack.Profile
	names, refs    []string
	problem, issue error
	idx            int
}

func (v *familyView) write(p fontpack.Profile, rev uint64) {
	b, err := familyData(p)
	if err == nil {
		err = v.ed.ApplyDocumentSource(v.d, familyHandler, rev, b)
	}
	v.issue = err
}
func formatRanges(spans []fontpack.Range) string {
	var parts []string
	for _, span := range spans {
		parts = append(parts, fmt.Sprintf("%04X-%04X", span.First, span.Last))
	}
	return strings.Join(parts, ", ")
}
func readRanges(s string) ([]fontpack.Range, error) {
	var spans []fontpack.Range
	if strings.TrimSpace(s) == "" {
		return nil, nil
	}
	for part := range strings.SplitSeq(s, ",") {
		a, b, both := strings.Cut(strings.TrimSpace(part), "-")
		if !both {
			b = a
		}
		first, err := strconv.ParseInt(a, 16, 32)
		if err != nil {
			return nil, err
		}
		last, err := strconv.ParseInt(b, 16, 32)
		if err != nil {
			return nil, err
		}
		spans = append(spans, fontpack.Range{First: rune(first), Last: rune(last)})
	}
	return spans, nil
}
func (v *familyView) edit(face int) {
	rev := v.rev
	p := v.profile
	p.Faces = slices.Clone(p.Faces)
	fields := []string{i18n.Tr("editor.gameui.font_weight", "Weight (1–1000)"), i18n.Tr("editor.gameui.italic", "Italic")}
	bools := []string{i18n.Tr("editor.gameui.upright", "Upright"), fields[1]}
	idx := func(value bool) string {
		if value {
			return bools[1]
		}
		return bools[0]
	}
	values := []string{strconv.Itoa(p.Weight), idx(p.Italic)}
	choices := [][]string{nil, bools}
	if face < 0 {
		fields = append(fields, i18n.Tr("editor.gameui.size_px", "Size (px)"), i18n.Tr("editor.gameui.leading_px", "Extra line spacing (px)"), i18n.Tr("editor.gameui.font_sample", "Sample text"), i18n.Tr("editor.gameui.required_symbols", "Required input characters"))
		values = append(values, fmt.Sprint(p.Size), fmt.Sprint(p.Leading), p.Samples, p.Input)
	} else {
		if len(v.names) == 0 {
			return
		}
		m := fontpack.Member{Weight: 400, Asset: v.refs[0]}
		if face < len(p.Faces) {
			m = p.Faces[face]
		}
		fields = append(fields, i18n.Tr("editor.gameui.face", "Typeface"), i18n.Tr("editor.gameui.unicode_ranges", "Ranges (0041-005A, 00C1) · blank for all"))
		values = []string{strconv.Itoa(m.Weight), idx(m.Italic), v.names[max(0, slices.Index(v.refs, m.Asset))], formatRanges(m.Ranges)}
		choices = append(choices, v.names)
	}
	for len(choices) < len(fields) {
		choices = append(choices, nil)
	}
	v.ed.Ask(context.Question{Title: i18n.Tr("editor.gameui.family", "Font family"), Fields: fields, Values: values, Choices: choices,
		Buttons: []string{i18n.Tr("editor.gameui.confirm_edit", "Apply changes"), i18n.Tr("editor.art.cancel", "Cancel")},
		Submit: func(x []string) {
			if len(x) != len(fields) || rev != v.rev {
				return
			}
			weight, err := strconv.Atoi(x[0])
			if err != nil {
				v.issue = err
				return
			}
			italic := x[1] == bools[1]
			if face < 0 {
				size, err := strconv.ParseFloat(x[2], 32)
				if err != nil {
					v.issue = err
					return
				}
				gap, err := strconv.ParseFloat(x[3], 32)
				if err != nil {
					v.issue = err
					return
				}
				p.Size, p.Leading, p.Samples, p.Input, p.Weight, p.Italic = float32(size), float32(gap), x[4], x[5], weight, italic
			} else {
				i := slices.Index(v.names, x[2])
				if i < 0 {
					return
				}
				spans, err := readRanges(x[3])
				if err != nil {
					v.issue = err
					return
				}
				m := fontpack.Member{Asset: v.refs[i], Weight: weight, Italic: italic, Ranges: spans}
				if face == len(p.Faces) {
					p.Faces = append(p.Faces, m)
				} else {
					p.Faces[face] = m
				}
			}
			v.write(p, rev)
		}})
}

func (v *familyView) draw(f *services.Frame, r mathx.Rect) {
	ui := f.UI
	rev := v.d.Source.Code.Rev()
	if !v.loaded || v.rev != rev || v.assets != v.ed.AssetRev {
		v.loaded, v.rev, v.assets = true, rev, v.ed.AssetRev
		v.profile, v.problem = fontpack.ParseProfile(v.d.Source.Code.Bytes())
		v.names, v.refs = faces(v.ed)
	}
	ui.Region(r)
	defer ui.PopCursor()
	if v.problem != nil {
		widgets.LabelWrapped(ui, v.problem.Error(), true)
		return
	}
	p := v.profile
	panel := ui.Cursor().Next(mathx.Clamp(r.H*.34, 64, 240))
	ui.Rect(panel, mathx.ColorRGB8(15, 28, 46))
	if v.ed.Loader != nil {
		err := v.preview.Draw(ui.List(), panel, v.ed.Renderer, v.ed.Loader, p, v.rev)
		if err != nil {
			widgets.LabelWrapped(ui, err.Error(), true)
		}
	}
	pv := &v.preview
	widgets.LabelDim(ui, fmt.Sprintf(i18n.Tr("editor.gameui.font_stats", "%d pages · %.2f MiB · %d missing"), pv.Pages, float32(pv.Bytes)/(1<<20), pv.Missing))
	for _, err := range []error{pv.Problem, v.issue} {
		if err != nil {
			widgets.LabelWrapped(ui, err.Error(), true)
		}
	}
	if widgets.Button(ui, i18n.Tr("editor.gameui.font_settings", "Size, weight and samples…")) {
		v.edit(-1)
	}
	names := make([]string, len(p.Faces))
	for i, m := range p.Faces {
		names[i] = m.Asset
		if j := slices.Index(v.refs, m.Asset); j >= 0 {
			names[i] = v.names[j]
		}
		names[i] = fmt.Sprintf("%d   %s   %d", i+1, names[i], m.Weight)
	}
	v.idx = min(v.idx, len(names)-1)
	widgets.Combo(ui, ui.ID("face"), ui.Cursor().Next(0), &v.idx, names, false)
	i := v.idx
	for j, u := range pv.Used {
		if u.ID.String() != p.Faces[i].Asset {
			continue
		}
		m := u.Metrics
		widgets.LabelWrapped(ui, fmt.Sprintf(i18n.Tr("editor.gameui.face_stats", "Priority %d · %d glyphs · %d units/em · ascent %.0f · descent %.0f · gap %.0f"), j+1, u.Glyphs, m.Units, m.Ascent, m.Descent, m.Gap), false)
	}
	if widgets.Button(ui, i18n.Tr("editor.gameui.font_details", "Face, style and ranges…")) {
		v.edit(i)
	}
	if len(names) < 16 && widgets.Button(ui, i18n.Tr("editor.gameui.append_face", "Add a fallback…")) {
		v.edit(len(names))
	}
	row := ui.Cursor().Next(0)
	row.W = (row.W - 6) / 3
	button := func(label string, enabled bool) bool {
		q := row
		row.X += row.W + 3
		if !enabled {
			ui.TextIn(q, label, ui.Theme.TextDim, core.AlignCenter)
			return false
		}
		return widgets.ButtonRect(ui, ui.ID(label), q, label)
	}
	up := button("↑", i > 0)
	down := button("↓", i+1 < len(names))
	remove := button("×", len(names) > 1)
	if up || down || remove {
		p.Faces = slices.Clone(p.Faces)
		if remove {
			p.Faces = slices.Delete(p.Faces, i, i+1)
		} else {
			j := i + 1
			if up {
				j = i - 1
			}
			p.Faces[i], p.Faces[j] = p.Faces[j], p.Faces[i]
			v.idx = j
		}
		v.write(p, rev)
	}
}
