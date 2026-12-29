//go:build !js

package export

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/assembly/builtin"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/project"
)

func TestCheckOnlyProfiles(t *testing.T) {
	p := watchProject(t)
	mobile := project.BuildPreset{Target: "web", Mode: project.BuildMobile}.Duplicate("Small screen")
	server := project.BuildPreset{Target: "host", Mode: project.BuildServer}.Duplicate("Headless")
	p.Builds = []project.BuildPreset{mobile, server}
	p.Override(mobile.ID, "display.renderScale", aetext.Float64(.75))
	p.Override(mobile.ID, "display.uiScale", aetext.Float64(1.25))
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	p, err := project.Load(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	snap, close, err := Fresh(p)
	if err != nil {
		t.Fatal(err)
	}
	defer close()
	for _, b := range p.Builds {
		t.Run(b.Mode, func(t *testing.T) {
			out := t.TempDir()
			kept := filepath.Join(out, "published")
			if err := os.WriteFile(kept, []byte("old"), 0600); err != nil {
				t.Fatal(err)
			}
			opt := Options{Project: p, Snapshot: snap, Out: out, Target: b.Target, Profile: b.Mode, PresetID: b.ID}
			if r, err := Export(opt); err == nil || r != nil || !strings.Contains(err.Error(), "--check") {
				t.Fatal("built a player", r, err)
			}
			opt.CheckOnly = true
			r, err := Export(opt)
			if r == nil || r.Preflight == nil || r.Preflight.CanBuild || r.Published || r.Out != "" || r.Binary != "" || r.Preflight.PreparedBytes <= 0 || r.Profile != b.Mode || r.PresetID != b.ID {
				t.Fatal(r, err)
			}
			var buf bytes.Buffer
			r.Print(&buf)
			if !strings.Contains(buf.String(), "Check only") {
				t.Fatal(buf.String())
			}
			if b.Mode == project.BuildServer {
				if err == nil || !r.Blocked || !slices.Equal(r.Modules, builtin.Headless().IDs()) {
					t.Fatal(r, err)
				}
				found := false
				for _, d := range r.Diagnostics {
					if d.Code == CodePreflight && strings.HasSuffix(d.Subject.File, ".aescene") && !d.Subject.Node.IsZero() {
						found = true
					}
				}
				if !found || !hasExportError(Check(p, snap, project.BuildServer, false), CodePreflight, "") {
					t.Fatal(r.Diagnostics)
				}
			} else {
				a := r.Preflight
				if err != nil || r.Blocked || !a.DirectTouch || a.UIDocuments == 0 || a.InputActions != 6 || a.RenderScale != .75 || a.UIScale != 1.25 {
					t.Fatal(err, a, r.Diagnostics)
				}
				if len(a.Screens) != 2 {
					t.Fatal(a.Screens)
				}
				for _, screen := range a.Screens {
					if screen.Controls == 0 || screen.MinSide <= 0 || !strings.HasSuffix(screen.Source, ".aeui") || screen.Element == "" {
						t.Fatal(screen)
					}
				}
				opt.PresetID = ""
				opt.MaxBytes = a.PreparedBytes - 1
				if bad, err := Export(opt); err == nil || bad == nil || !bad.Blocked || !strings.Contains(bad.Issues[len(bad.Issues)-1].Message, "budget") {
					t.Fatal(bad, err)
				}
			}
			if raw, err := os.ReadFile(kept); err != nil || string(raw) != "old" {
				t.Fatal("existing output changed")
			}
			if files, err := os.ReadDir(out); err != nil || len(files) != 1 {
				t.Fatal("new files created", files, err)
			}
		})
	}
}

func TestHeadlessProjectCheck(t *testing.T) {
	p, err := project.Create(t.TempDir(), "Headless", false)
	if err != nil {
		t.Fatal(err)
	}
	writeMaterialExportSource(t, p.Root, "scenes/main.aescene", `scene version=1 {
 node "11223344556677889900aabbccddeeff" name="State" {}
 }`)
	snap, done, err := Fresh(p)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	for _, e := range snap.idx.Entries() {
		if e.Source == "scenes/main.aescene" {
			p.MainScene = e.ID
		}
	}
	if err = p.Save(); err != nil {
		t.Fatal(err)
	}
	opt := Options{Project: p, Snapshot: snap, Profile: project.BuildServer, CheckOnly: true}
	r, err := Export(opt)
	if err != nil || r.Preflight == nil || r.Preflight.CanBuild || r.Blocked || r.Published || r.Preflight.PreparedBytes == 0 || len(r.Preflight.Screens) > 0 {
		t.Fatal(err, r)
	}
}

func TestScreenCheckVisibleArea(t *testing.T) {
	button := uidoc.Element{Visible: true, Enabled: true, Kind: "button", Bounds: mathx.Rect{X: 340, Y: 100, W: 100, H: 50}}
	button.Control.Focusable = true
	hidden, disabled := button, button
	hidden.Control.Hidden = true
	disabled.Enabled = false
	hidden.Bounds.W, disabled.Bounds.W = 1, 2
	tpl := &uidoc.Template{
		Root: &uidoc.Document{Size: mathx.Vec2{X: 360, Y: 800}, Scaling: uidoc.Scaling{Mode: "constant", Responsive: true}},
		Items: []uidoc.Placement{
			{Parent: -1, Element: uidoc.Element{Kind: "panel", Visible: true, Enabled: true}},
			{Parent: 0, Element: button}, {Parent: 0, Element: hidden}, {Parent: 0, Element: disabled},
		},
	}
	var boxes []uidoc.Box
	for _, tc := range []struct{ w, h, side int }{{360, 800, 20}, {800, 360, 50}} {
		v := ScreenCheck{Width: tc.w, Height: tc.h}
		boxes = v.inspect(tpl, "menu.aeui", 1, boxes)
		if v.Controls != 1 || v.MinSide != tc.side || v.Source != "menu.aeui" {
			t.Fatal(v, boxes)
		}
	}
}
