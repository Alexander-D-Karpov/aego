package scripteditor

import (
	"bytes"
	"strings"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/render/text"
	"go.akarpov.ru/aego/script/langsvc"
	"go.akarpov.ru/aego/script/workspace"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/theme"
	"go.akarpov.ru/aego/ui/widgets"
)

func hintFixture(t *testing.T) (*Panel, *document.AssetDocument, *document.Manager) {
	t.Helper()
	root := t.TempDir()
	docs := document.NewManager(document.Options{Root: root})
	if err := docs.Handlers().Register(document.Handler{ID: "test.animation", Kinds: []asset.ArtifactKind{asset.ArtAnim},
		TextSource: true, Capabilities: document.View | document.EditSource}); err != nil {
		t.Fatal(err)
	}
	const path = "assets/walk.aeanim"
	if err := document.WriteAtomic(docs.Abs(path), []byte("unchanged source\n")); err != nil {
		t.Fatal(err)
	}
	d, err := docs.OpenAsset(document.AssetRequest{Asset: ids.AssetID{Lo: 9}, Kind: asset.ArtAnim, Path: path})
	if err != nil {
		t.Fatal(err)
	}
	d.SourceHint = i18n.T("editor.document.animation_source", "Source view. To use the Timeline, save source changes and bind this clip to the selected node.")
	ed := &context.Editor{Docs: docs}
	h := &Host{d: Deps{Docs: ed}}
	return &Panel{host: h, doc: d.Source, fid: core.IDOf("hint-test")}, d, docs
}

func TestSourceHintTracksSharedAssetAndLanguage(t *testing.T) {
	p, d, docs := hintFixture(t)
	oldLanguage := i18n.Default().Language()
	t.Cleanup(func() { i18n.Default().SetLanguage(oldLanguage) })
	d.Source.Note = "an independent note"
	original := bytes.Clone(d.Source.Code.Bytes())
	i18n.Default().SetLanguage(i18n.English)
	english := p.sourceHint()
	i18n.Default().SetLanguage(i18n.Russian)
	russian := p.sourceHint()
	if !strings.Contains(english, "Timeline") || !strings.Contains(russian, "исходника") || english == russian {
		t.Fatalf("hint does not follow UI language: en=%q ru=%q", english, russian)
	}
	other := &Panel{host: p.host, doc: &document.ScriptDocument{}}
	if other.sourceHint() != "" {
		t.Fatal("a different Code document received the hint")
	}
	if d.Source.Note != "an independent note" || d.Source.Dirty() || !bytes.Equal(d.Source.Code.Bytes(), original) {
		t.Fatal("showing a hint altered the source or an independent note")
	}
	release := d.Source.RetainView()
	defer release()
	if err := docs.CloseAsset(d.Asset, false); err != nil {
		t.Fatal(err)
	}
	if p.sourceHint() != "" || docs.Script(d.Path) != d.Source {
		t.Fatal("closing the asset did not detach its hint while preserving the Code view")
	}
}

func TestSourceHintFitsCodePane(t *testing.T) {
	p, d, _ := hintFixture(t)
	oldLanguage := i18n.Default().Language()
	t.Cleanup(func() { i18n.Default().SetLanguage(oldLanguage) })
	font := text.NewFont(14, 1, 16, 12)
	for r := rune(32); r < 127; r++ {
		font.SetGlyph(r, text.FontGlyph{Advance: 8})
	}
	for _, lang := range []string{i18n.English, i18n.Russian} {
		i18n.Default().SetLanguage(lang)
		for _, light := range []bool{false, true} {
			for _, size := range []mathx.Vec2{{X: 210, Y: 200}, {X: 390, Y: 180}, {X: 850, Y: 200}, {X: 210, Y: 40}} {
				ui := core.New(font)
				ui.Theme = theme.Editor()
				if light {
					ui.Theme = theme.Light()
				}
				ui.Begin(&input.State{}, mathx.Vec2{X: 1000, Y: 500}, 1)
				overflow := false
				ui.Overflow = func(string, float32, float32) { overflow = true }
				area := mathx.Rect{X: 10, Y: 20, W: size.X, H: size.Y}
				height := p.drawSourceHint(ui, area)
				pad, row := ui.Theme.Padding, ui.Theme.RowHeight
				lines := widgets.WrapLines(ui, p.sourceHint(), area.W-2*pad)
				want := float32(min(len(lines), int((area.H-2*pad)/row)))*row + 2*pad
				if height != want || height > area.H || overflow || ui.List().Empty() {
					t.Fatalf("%s light=%v size=%v: height=%v want=%v overflow=%v", lang, light, size, height, want, overflow)
				}
				if depth := ui.List().ClipDepth(); depth != [4]int{} {
					t.Fatalf("unbalanced hint clip: %v", depth)
				}
				ui.End()
			}
		}
	}
	if d.Source.Dirty() || string(d.Source.Code.Bytes()) != "unchanged source\n" {
		t.Fatal("drawing the hint modified the source")
	}
}

func TestSourceHintFullPanelReservesEditingAndOtherRows(t *testing.T) {
	fixture, d, _ := hintFixture(t)
	ws, err := workspace.Open(workspace.Config{Root: t.TempDir(), Module: "game"})
	if err != nil {
		t.Fatal(err)
	}
	fixture.host.ws, fixture.host.lang = ws, langsvc.New(ws, nil)
	// The routing test covers asynchronous language jobs separately.
	d.Source.ReadOnly = true
	p := newPanel(fixture.host, d.Source)
	defer p.releaseDoc()
	font := text.NewFont(14, 1, 16, 12)
	for r := rune(32); r < 127; r++ {
		font.SetGlyph(r, text.FontGlyph{Advance: 8})
	}
	for _, tc := range []struct {
		name              string
		width, height     float32
		conflict, replace bool
	}{
		{"normal", 390, 260, false, false},
		{"conflict and replace", 390, 260, true, true},
		{"short pane", 390, 150, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p.conflict = tc.conflict
			p.find.open, p.find.replace = tc.replace, tc.replace
			ui := core.New(font)
			ui.Theme = theme.Editor()
			r := mathx.Rect{X: 10, Y: 10, W: tc.width, H: tc.height}
			frame := &services.Frame{UI: ui}
			draw := func() mathx.Rect {
				ui.Begin(&input.State{}, mathx.Vec2{X: 800, Y: 600}, 1)
				p.Draw(frame, r)
				area := p.area
				ui.End()
				return area
			}
			hint := d.SourceHint
			with := draw()
			d.SourceHint = i18n.Text{}
			without := draw()
			d.SourceHint = hint
			if with.Y < without.Y || with.Y+with.H > r.Y+r.H || with.H < min(ui.Theme.RowHeight, without.H) {
				t.Fatalf("hint obscured another control or editing area: with=%+v without=%+v", with, without)
			}
			if tc.name != "short pane" && with.Y <= without.Y {
				t.Fatalf("the full Code panel did not draw its hint: with=%+v without=%+v", with, without)
			}
		})
	}
}
