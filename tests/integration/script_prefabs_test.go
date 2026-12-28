package integration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.akarpov.ru/aego/app/agent"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/panels/references"
	"go.akarpov.ru/aego/editor/panels/scripteditor"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/project"
)

func TestScriptPrefabReferences(t *testing.T) {
	const (
		src      = "scripts/choose/choose.aes"
		room     = "prefabs/rooms/night.aeprefab"
		other    = "prefabs/rooms2/spare.aeprefab"
		fallback = "prefabs/start.aeprefab"
	)
	root := copyExample(t, "last-signal")
	write := func(name, data string) {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for i, name := range []string{room, other, fallback} {
		write(name, fmt.Sprintf(`prefab version=1 {
 node "%032x" name="Room" enabled=true layers=1 {}
}
`, i+1))
	}
	write(src, `package choose
import "aego/scene"
script Choose {
 @export var Variant string = "night"
 func Ready() {
  room := scene.PrefabOr(Variant + ".aeprefab", "prefabs/rooms", "prefabs/start.aeprefab")
  scene.Instantiate(room, nil)
 }
}
`)
	p, err := project.Load(root)
	if err != nil {
		t.Fatal(err)
	}

	command := func(fail bool, args ...string) []agent.HitView {
		t.Helper()
		var buf, stderr bytes.Buffer
		rc := agent.Main(p, append(args, "--json"), &buf, &stderr, agent.Options{})
		if (rc != 0) != fail || fail && !strings.Contains(buf.String()+stderr.String(), src) {
			t.Fatalf("%v: %d %s %s", args, rc, buf.String(), stderr.String())
		}
		var result struct{ Value []agent.HitView }
		if !fail {
			if err := json.Unmarshal(buf.Bytes(), &result); err != nil {
				t.Fatal(err, buf.String())
			}
		}
		return result.Value
	}
	files := command(false, "refs", "find", src, "--requires")
	if len(files) != 3 || files[0].Path != room || files[1].Path != fallback || files[2].Path != "script:scripts" || len(files[0].Places) != 1 || len(files[1].Places) != 1 {
		t.Fatalf("disk dependencies: %+v", files)
	}
	for _, path := range []string{room, fallback} {
		users := command(false, "refs", "find", path)
		if len(users) != 1 || users[0].Path != src || len(users[0].Places) != 1 || !strings.Contains(users[0].Places[0], "· 6") {
			t.Fatalf("disk users of %s: %+v", path, users)
		}
		command(true, "asset", "delete", path, "--dry-run")
		command(true, "refs", "fix", path, other, "--dry-run")
	}
	if users := command(false, "refs", "find", other); len(users) != 0 {
		t.Fatalf("unrelated folder: %+v", users)
	}
	s, replace, _, _ := openCodeFixture(t, p, src, src)
	ctx := s.App.Context()
	g := s.App.References()
	doc := ctx.Docs.Script(src)
	source, ok := ctx.Pipeline.Lookup(src)
	if !ok {
		t.Fatal("source not indexed")
	}
	var prev uint64
	check := func(folder, selected string, dirty bool) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for {
			s.Step()
			gen, ready := g.Scripts.ScriptRevision()
			if ready && gen > prev && strings.Contains(string(doc.Code.Bytes()), folder) {
				prev = gen
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("analysis stuck at %d (ready %t), previous %d", gen, ready, prev)
			}
			time.Sleep(time.Millisecond)
		}
		outgoing, err := g.Requires(source)
		if err != nil {
			problems, _ := ctx.Code.LiveProblems()
			t.Fatal(err, problems, g.Scripts.PrefabLinks())
		}
		for _, path := range []string{fallback, room, other} {
			id, ok := ctx.Pipeline.Lookup(path)
			if !ok {
				t.Fatal(path)
			}
			want := path == fallback || path == selected
			target := folder
			if path == fallback {
				target = fallback
			}
			offset := strings.Index(string(doc.Code.Bytes()), target)
			for _, reverse := range []bool{true, false} {
				hits, expected := outgoing, path
				if reverse {
					hits, expected = g.Find(id), src
				}
				n := 0
				for _, hit := range hits {
					if hit.Ref.Path != expected {
						continue
					}
					n++
					if hit.Dirty != dirty || !hit.Open || len(hit.Places) != 1 || len(hit.Scripts) != 1 || hit.Err != nil {
						t.Fatalf("bad hit for %s reverse=%t %+v", path, reverse, hit)
					}
					a := hit.Scripts[0]
					if a.File != src || a.Line != 6 || a.Offset != offset || a.Target != target || a.Folder != (path != fallback) {
						t.Fatalf("%s reverse=%t offset=%d got %+v", path, reverse, offset, a)
					}
				}
				if n > 1 || (n == 1) != want {
					t.Fatalf("path=%s reverse=%t hits=%d want=%t links=%v", path, reverse, n, want, g.Scripts.PrefabLinks())
				}
			}
		}
	}
	check("prefabs/rooms", room, false)
	roomID, _ := ctx.Pipeline.Lookup(room)
	prior, err := g.PlanDelete([]ids.AssetID{roomID})
	if err != nil || len(prior.Users) != 1 || prior.Users[0].Path != src {
		t.Fatal("room preview", prior, err)
	}
	replace(src, "prefabs/rooms", "prefabs/rooms2")
	check("prefabs/rooms2", other, true)
	if err := prior.Apply(); err == nil {
		t.Fatal("deletion ignored an unsaved change to PrefabOr")
	}
	if _, ok := ctx.Pipeline.Lookup(room); !ok {
		t.Fatal("stale deletion removed room")
	}
	otherID, _ := ctx.Pipeline.Lookup(other)
	updated, err := g.PlanDelete([]ids.AssetID{otherID})
	if err != nil || len(updated.Users) != 1 || updated.Users[0].Path != src {
		t.Fatal("dirty preview", updated, err)
	}
	cmd, ok := ctx.Commands.Get(scripteditor.CommandDependencies)
	if !ok || cmd.Icon != "panel.references" || !ctx.Commands.Enabled(cmd.ID) {
		t.Fatal("missing Code dependencies action")
	}
	if err := ctx.Commands.Run(cmd.ID); err != nil {
		t.Fatal(err)
	}
	s.Step()
	ws := s.App.Workspace()
	ref, ok := ws.Panel(references.ID)
	if !ok || !ws.Visible(references.ID) || ref.(*references.Panel).Target() != source || !doc.Dirty() {
		t.Fatal("Code did not open the current script's dependencies")
	}
	th := ctx.UI.Theme
	clickRow := func(row int) {
		t.Helper()
		for range 2 {
			s.Step()
		}
		r, ok := ws.Tree.PanelRect(references.ID)
		if !ok {
			t.Fatal("dependencies hidden")
		}
		top := r.Y + th.Padding + 4*(th.RowHeight+th.Spacing)
		click(t, s, mathx.V2(r.X+80, top+th.RowHeight*(float32(row)+.5)))
		s.Step()
	}
	clickRow(1)
	if want := strings.Index(string(doc.Code.Bytes()), "prefabs/rooms2"); doc.Code.Cursor() != want || ws.Focused() != scripteditor.PanelID(src) {
		t.Fatalf("folder link focused %s at %d, want %d", ws.Focused(), doc.Code.Cursor(), want)
	}
	for _, mods := range []input.Mods{0, input.ModShift} {
		push(t, s, key(input.KeyF12, mods)...)
		s.Step()
		if ws.Focused() != references.ID || ref.(*references.Panel).Target() != source {
			t.Fatalf("folder lookup with modifiers %v focused %s", mods, ws.Focused())
		}
		if mods == 0 {
			clickRow(1)
		}
	}
	clickRow(0)
	if ctx.Docs.Find(other) == nil {
		t.Fatal("dependency heading did not open prefab", ws.Focused())
	}
	ctx.Open(context.AtOffset(src, 0))
	s.Step()
	if !doc.Code.Undo() {
		t.Fatal("undo rejected")
	}
	check("prefabs/rooms", room, false)
}
