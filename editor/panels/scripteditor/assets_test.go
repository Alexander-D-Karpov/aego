package scripteditor

import (
	"strings"
	"testing"

	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/code"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/render/text"
	"go.akarpov.ru/aego/script/bind"
	"go.akarpov.ru/aego/script/langsvc"
	"go.akarpov.ru/aego/script/workspace"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/theme"
)

func TestAssetReferenceKeysFollowUnsavedSource(t *testing.T) {
	target := ids.AssetID{Hi: 1, Lo: 2}
	src := "source { note=\"asset(\\\"" + target.String() + "\\\")\" texture=asset ( \"" + target.String() + "\" ) }"
	c := code.New([]byte(src))
	ctx := new(context.Editor)
	var revealed string
	var shown ids.AssetID
	ctx.RevealPath = func(s string) { revealed = s }
	h := &Host{d: Deps{Nav: ctx, AssetPath: func(id ids.AssetID) string {
		if id == target {
			return "assets/effect.png"
		}
		return ""
	}, AssetUsers: func(id ids.AssetID) { shown = id }}}
	p := &Panel{host: h, doc: &document.ScriptDocument{Code: c, Path: "assets/scene.aemat"}}
	if id, _ := p.assetAt(strings.Index(src, target.String())); !id.IsZero() {
		t.Fatal("string interpreted as an asset")
	}
	at := strings.LastIndex(src, target.String())
	c.SetCursor(at+8, false)
	ui := core.New(text.NewFont(14, 1, 18, 14))
	ui.Theme = theme.Editor()
	key := func(mod input.Mods) {
		in := new(input.State)
		in.ApplyKeyDown(input.KeyF12, 0, mod, false)
		ui.Begin(in, mathx.Vec2{X: 400, Y: 300}, 1)
		p.command(ui, false, mod.Has(input.ModShift), false)
		ui.End()
	}
	key(0)
	if revealed != "assets/effect.png" || !shown.IsZero() {
		t.Fatal(revealed, shown)
	}
	key(input.ModShift)
	if shown != target {
		t.Fatal(shown)
	}
	missing := ids.AssetID{Lo: 1234}
	c.Select(at, at+32)
	c.ReplaceSelection(missing.String())
	c.SetCursor(at+2, false)
	key(0)
	if shown != missing || !c.Dirty() {
		t.Fatal(shown)
	}
	p.doc.Path = "scripts/actor.aes"
	if id, _ := p.assetAt(at); !id.IsZero() {
		t.Fatal("a script string resolved as an asset")
	}
}

func TestPrefabCallAssetKeys(t *testing.T) {
	const path = "scripts/rooms/choose.aes"
	const src = `package rooms
import "aego/scene"
func Choose(name string) {
 // scene.PrefabOr("unused.aeprefab", "prefabs", "prefabs/start.aeprefab")
 scene.PrefabOr("a.aeprefab", "prefabs/rooms", "prefabs/start.aeprefab")
 scene.PrefabOr(name, "prefabs/night", "prefabs/start.aeprefab")
}`
	r := bind.NewManifest()
	bind.Proc3(r.Module("aego/scene"), "PrefabOr", func(*bind.Ctx, string, string, string) {})
	if err := r.Freeze(); err != nil {
		t.Fatal(err)
	}
	ws, err := workspace.Open(workspace.Config{Root: t.TempDir(), Module: "game", Bindings: r.Table()})
	if err != nil {
		t.Fatal(err)
	}
	ws.SetOverlay(path, []byte(src))
	lang := langsvc.New(ws, nil)
	h := NewHost(lang)
	a, b := ids.AssetID{Lo: 1}, ids.AssetID{Lo: 2}
	paths := map[string]ids.AssetID{"prefabs/rooms/a.aeprefab": a, "prefabs/start.aeprefab": b}
	var revealed string
	var users ids.AssetID
	h.d = Deps{
		Nav:        &context.Editor{RevealPath: func(s string) { revealed = s }},
		PrefabCall: pipeline.PrefabCall{Module: "aego/scene", Function: "PrefabOr"},
		PrefabID:   func(name string) ids.AssetID { return paths[name] },
		AssetPath: func(id ids.AssetID) string {
			for k, v := range paths {
				if id == v {
					return k
				}
			}
			return ""
		},
		AssetUsers: func(id ids.AssetID) { users = id },
	}
	c := code.New([]byte(src))
	p := &Panel{host: h, doc: &document.ScriptDocument{Code: c, Path: path}, snap: lang.Refresh(), snapRev: c.Rev()}
	ui := core.New(text.NewFont(14, 1, 18, 14))
	ui.Theme = theme.Editor()
	for _, tc := range []struct {
		needle string
		mod    input.Mods
	}{{"a.aeprefab", 0}, {"prefabs/start", input.ModShift}} {
		c.SetCursor(strings.LastIndex(src, tc.needle)+2, false)
		in := new(input.State)
		in.ApplyKeyDown(input.KeyF12, 0, tc.mod, false)
		ui.Begin(in, mathx.Vec2{X: 400, Y: 300}, 1)
		p.command(ui, false, tc.mod.Has(input.ModShift), false)
		ui.End()
	}
	if paths[revealed] != a || users != b {
		t.Fatalf("reveal=%q users=%v diagnostics=%v", revealed, users, p.snap.Diagnostics)
	}
	if id, _ := p.assetAt(strings.Index(src, "prefabs/start") + 1); !id.IsZero() {
		t.Fatal("followed comment")
	}
	links := h.PrefabLinks()
	if len(links) != 4 {
		t.Fatal(links)
	}
	folders := 0
	for _, link := range links {
		if link.File != path || link.Line < 5 || link.Line > 6 || src[link.Offset-1] != '"' {
			t.Fatal(link)
		}
		if link.Folder {
			folders++
			if link.Target != "prefabs/night" {
				t.Fatal(link)
			}
		}
	}
	if folders != 1 {
		t.Fatal(links)
	}
	c.ReplaceSelection("x")
	ws.SetOverlay(path, c.Bytes())
	if id, _ := p.assetAt(c.Cursor()); !id.IsZero() || len(h.PrefabLinks()) != 0 {
		t.Fatal("stale link")
	}
}
