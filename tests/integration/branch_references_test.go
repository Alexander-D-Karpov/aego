package integration

import (
	"bytes"
	"slices"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/refs"
	"go.akarpov.ru/aego/editor/panels/references"
	"go.akarpov.ru/aego/editor/panels/scripteditor"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/tests/storyreplay"
)

func TestBranchReferences(t *testing.T) {
	defer i18n.Default().SetLanguage(i18n.Default().Language())
	assetVariants(t, checkBranchReferences)
}

func checkBranchReferences(t *testing.T, name string, current, extension, live bool) {
	root := copyExample(t, "last-signal")
	raw, err := storyreplay.AddBranchTakes(root)
	if err != nil {
		t.Fatal(err)
	}
	s := openAssetProject(t, root, current, extension, live)
	ctx := s.App.Context()
	g := s.App.References()
	source, ok := ctx.Pipeline.Lookup(storyreplay.RelayPath)
	if !ok {
		t.Fatal("dialogue was not imported")
	}
	clips := []struct{ language, id string }{{"en", "15a10000000000000000000000000003"}, {"ru", "15a10000000000000000000000000004"}}
	labels := []string{"Release (open)", "Sealed (sealed)", "Instructions (location)"}
	if live {
		d, err := ctx.Docs.OpenScript(storyreplay.RelayPath)
		if err != nil {
			t.Fatal(err)
		}
		d.Code.Replace(0, 0, "// Проверка дублей\n")
		before := `id="radio" language="en"`
		i := bytes.Index(d.Code.Bytes(), []byte(before))
		if i < 0 {
			t.Fatal("missing take")
		}
		d.Code.Replace(i, len(before), `id="эфир" language="en"`)
		if !d.Dirty() {
			t.Fatal("missing draft")
		}
		raw = d.Code.Bytes()
	}
	requirements, err := g.Requires(source)
	if err != nil {
		t.Fatal(err)
	}
	plan := bundle.BuildPlan(ctx.Pipeline.Index(), s.Project.MainScene, nil)
	for index, clip := range clips {
		target, err := ids.ParseAssetID(clip.id)
		if err != nil {
			t.Fatal(err)
		}
		var incoming, outgoing []refs.Place
		for _, hit := range g.Find(target) {
			if hit.Ref.Asset == source {
				if hit.Err != nil || hit.Dirty != live {
					t.Fatalf("incoming: %+v", hit)
				}
				incoming = append(incoming, hit.Places...)
			}
		}
		for _, hit := range requirements {
			if hit.Ref.Asset == target {
				if hit.Err != nil || hit.Dirty != live {
					t.Fatalf("outgoing: %+v", hit)
				}
				outgoing = append(outgoing, hit.Places...)
			}
		}
		if len(incoming) != len(labels) || !slices.Equal(outgoing, incoming) {
			t.Fatalf("directions differ or incomplete: %v / %v", incoming, outgoing)
		}
		offsets := make([]int, len(labels))
		start := 0
		for i, place := range incoming {
			if place.Owner != labels[i] || place.Language != clip.language || place.Field != []string{"takes[0].clip", "takes[1].clip"}[index] {
				t.Fatalf("ambiguous use %d: %+v", i, place)
			}
			at := bytes.Index(raw[start:], []byte(`clip=asset("`+clip.id+`")`))
			if at < 0 {
				t.Fatal("missing use", i)
			}
			offsets[i] = start + at + len("clip=asset(\"")
			prefix := raw[:offsets[i]]
			if place.Pos.Line != bytes.Count(prefix, []byte("\n"))+1 || place.Pos.Col != len(prefix)-bytes.LastIndexByte(prefix, '\n') {
				t.Fatal("stale position", place.Pos)
			}
			start = offsets[i] + 1
		}
		checkSingleInclusion(t, plan, source, target)
		ws := s.App.Workspace()
		ws.Show(references.ID)
		panel, ok := ws.Panel(references.ID)
		if !ok {
			t.Fatal("references panel missing")
		}
		for i, label := range labels {
			ws.Focus(references.ID)
			panel.(*references.Panel).ShowMatchingDependencies(source, label+" · "+clip.language)
			for range 2 {
				s.Step()
			}
			r, ok := ws.Tree.PanelRect(references.ID)
			if !ok {
				t.Fatal("references panel hidden")
			}
			th := ctx.UI.Theme
			click(t, s, mathx.V2(r.X+80, r.Y+th.Padding+4*(th.RowHeight+th.Spacing)+1.5*th.RowHeight))
			s.Step()
			doc := ctx.Docs.Script(storyreplay.RelayPath)
			if doc == nil || ws.Focused() != scripteditor.PanelID(storyreplay.RelayPath) {
				t.Fatalf("did not focus %s %s from %q", label, clip.language, ws.Focused())
			}
			if doc.Code.Cursor() != offsets[i] || doc.Dirty() != live || !bytes.Equal(doc.Code.Bytes(), raw) {
				t.Fatalf("source changed or cursor %d expected %d", doc.Code.Cursor(), offsets[i])
			}
			push(t, s, key(input.KeyF12, input.ModShift)...)
			s.Step()
			if ws.Focused() != references.ID || panel.(*references.Panel).Target() != target {
				t.Fatalf("Shift+F12 did not follow %s %s in Code", label, clip.language)
			}
		}
	}
	for _, action := range []string{"open", "seal", "localized"} {
		t.Logf("branches %s/%s checked", name, action)
	}
}

func checkSingleInclusion(t *testing.T, plan *bundle.Plan, source, target ids.AssetID) {
	t.Helper()
	sizes := map[ids.AssetID]int64{}
	for _, reason := range plan.Reasons {
		if _, duplicate := sizes[reason.AssetID]; duplicate {
			t.Fatal("duplicate reason", reason.Name)
		}
		sizes[reason.AssetID] = reason.SizeBytes
		if reason.AssetID == target && !slices.Contains(reason.Parents, source) {
			t.Fatal("no dialogue parent", reason)
		}
	}
	if sizes[target] <= 0 {
		t.Fatal("clip not prepared or unreachable", target)
	}
	seen := map[ids.AssetID]bool{}
	for _, b := range plan.Bundles {
		var total int64
		for _, id := range b.Assets {
			if seen[id] {
				t.Fatal("duplicate asset", id)
			}
			seen[id] = true
			total += sizes[id]
		}
		if b.Bytes != total {
			t.Fatal("size mismatch", b.Name, total, b.Bytes)
		}
	}
	if !seen[target] {
		t.Fatal("clip not in any bundle")
	}
}
