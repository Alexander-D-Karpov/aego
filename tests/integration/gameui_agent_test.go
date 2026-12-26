package integration

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"go.akarpov.ru/aego/app/agent"
	"go.akarpov.ru/aego/app/agentui/backend"
	"go.akarpov.ru/aego/app/edit"
	"go.akarpov.ru/aego/app/edit/agentbridge"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/project"
)

func TestGameUIAgentRevisionAndSave(t *testing.T) {
	root := copyExample(t, "ui-coop")
	p, err := project.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	s, err := edit.Open(p, edit.Config{Headless: true, NoWatch: true, Logger: log.Nop(), OpenPath: bridgeScene})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Step()
	b, err := agentbridge.Start(s.AgentConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	ed := s.App.Context()
	env := bridgeEnv{root: root, s: s, ctx: ed, b: b}
	const file = "assets/console.aeui"
	const element = "14100000000000000000000000007001"
	id := assetAt(t, ed, file)
	doc, err := ed.OpenAsset(id)
	if err != nil {
		t.Fatal(err)
	}
	original := readRel(t, ed, file)
	before := bytes.Replace([]byte(original), []byte("Signal Station"), []byte("Working HUD"), 1)
	if err := doc.Binding.ApplySource(doc.Source.Code.Rev(), before); err != nil {
		t.Fatal(err)
	}
	wait := func() {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		for doc.WorkingPreview.Pending && time.Now().Before(deadline) {
			s.Step()
			time.Sleep(time.Millisecond)
		}
		if doc.WorkingPreview.Pending || doc.WorkingPreview.Error != "" {
			t.Fatal(doc.WorkingPreview.Error)
		}
	}
	wait()
	call := func(tool string, args map[string]any, fail bool) string {
		t.Helper()
		if args["file"] == nil {
			args["file"] = file
		}
		events := results(env.turn(t, []backend.Step{{Tool: tool, Args: args}, {Text: "done"}}, env.approveAll))
		if len(events) != 1 {
			t.Fatalf("%s: %d tool results", tool, len(events))
		}
		if events[0].Failed != fail {
			t.Fatalf("%s failed=%t %.280s", tool, events[0].Failed, events[0].Result)
		}
		return events[0].Result
	}
	revision := func() string {
		t.Helper()
		text := call("ui_get", map[string]any{}, false)
		var result struct {
			Value struct{ Revision, Origin string }
		}
		if json.Unmarshal([]byte(text), &result) != nil || result.Value.Origin != "live" || result.Value.Revision == "" || !strings.Contains(text, "Working HUD") {
			t.Fatalf("missing live document: %.180s", text)
		}
		return result.Value.Revision
	}
	first := revision()
	edits := `[{"op":"insert","kind":"label","id":"` + element + `","parent":"14100000000000000000000000000001","name":"Counter","fields":{"bindings":"[{source=component path=\"gameplay.Health.current\" target=text format=\"HP {value}\"}]" }},{"op":"set","id":"` + element + `","fields":{"rect":"[16,68,120,24]"}}]`
	call("ui_patch", map[string]any{"revision": first, "edits": edits, "dry-run": true}, false)
	if first != revision() {
		t.Fatal("preview mutated the document")
	}
	call("ui_patch", map[string]any{"revision": first, "edits": edits}, false)
	wait()
	next := revision()
	if first == next || !bytes.Contains(doc.Source.Code.Bytes(), []byte(element)) || readRel(t, ed, file) != original {
		t.Fatal("batch did not apply to working source")
	}
	if msg := call("ui_patch", map[string]any{"revision": first, "edits": edits}, true); !strings.Contains(msg, "revision") {
		t.Fatalf("stale: %s", msg)
	}
	if revision() != next {
		t.Fatal("stale proposal changed the document")
	}
	if result := call("ui_layout", map[string]any{"profile": `{"width":960,"height":540,"x":300,"y":320,"language":"ru","catalog":"assets/station.aeloc","expansion":25}`}, false); !strings.Contains(result, element) || !strings.Contains(result, "Bounds") {
		t.Fatal("missing placement")
	}
	if err = ed.UndoAsset(doc); err != nil {
		t.Fatal(err)
	}
	wait()
	if !bytes.Equal(doc.Source.Code.Bytes(), before) {
		t.Fatal("one Undo must preserve the earlier edit")
	}
	if err = ed.RedoAsset(doc); err != nil {
		t.Fatal(err)
	}
	wait()
	call("ui_save", map[string]any{"revision": revision()}, false)
	if doc.Dirty() || !strings.Contains(readRel(t, ed, file), element) {
		t.Fatal("revision not saved")
	}
	if err = ed.Docs.CloseAsset(id, false); err != nil {
		t.Fatal(err)
	}
	doc, err = ed.OpenAsset(id)
	if err != nil || !bytes.Contains(doc.Source.Code.Bytes(), []byte(element)) {
		t.Fatal("reopen", err)
	}
}

func TestGameUIAgentOnDisk(t *testing.T) {
	p, err := project.Load(copyExample(t, "ui-coop"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := agent.Open(p, agent.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	call := func(name string, args agent.Args) *agent.Output {
		t.Helper()
		cmd, ok := agent.Find(name)
		if !ok || cmd.ResultSchema() == nil {
			t.Fatalf("no result schema for %s", name)
		}
		out, err := agent.Run(s, name, args)
		if err != nil || !out.OK {
			t.Fatalf("%s: %v", name, err)
		}
		return out
	}
	revision := func(out *agent.Output) string {
		t.Helper()
		data, err := json.Marshal(out.Value)
		var v struct{ Origin, Revision string }
		if err != nil || json.Unmarshal(data, &v) != nil || v.Origin != "disk" || v.Revision == "" {
			t.Fatalf("expected disk revision, %.160s %v", data, err)
		}
		return v.Revision
	}
	call("ui.list", nil)
	const file = "assets/exit.aeui"
	create := agent.Args{"file": file, "template": "pause", "dry-run": true}
	call("ui.create", create)
	delete(create, "dry-run")
	call("ui.create", create)
	get := call("ui.get", agent.Args{"file": file})
	var panel struct{ Root string }
	b, _ := json.Marshal(get.Value)
	if json.Unmarshal(b, &panel) != nil || panel.Root == "" {
		t.Fatal("screen root")
	}
	change := agent.Args{"file": file, "revision": revision(get), "edits": `[{"op":"set","id":"` + panel.Root + `","name":"Exit"}]`}
	rev := revision(call("ui.patch", change))
	if _, err = agent.Run(s, "ui.patch", change); err == nil {
		t.Fatal("stale change")
	}
	call("ui.save", agent.Args{"file": file, "revision": rev})
	for _, bad := range []string{`{}{}`, `{"safe":[640,0,640,0]}`, `{"density":0}`} {
		if _, err = agent.Run(s, "ui.layout", agent.Args{"file": file, "profile": bad}); err == nil {
			t.Fatal("accepted invalid profile", bad)
		}
	}
	if rev != revision(call("ui.layout", agent.Args{"file": file, "profile": `{"width":720,"height":360}`})) {
		t.Fatal("layout revision mismatch")
	}
	const table = "assets/station.aeloc"
	old := revision(call("locale.get", agent.Args{"file": table}))
	patch := agent.Args{"file": table, "revision": old, "edits": `[{"op":"set","key":"station.title","language":"ru","text":"Радар"},{"op":"rename","key":"station.title","name":"heading"}]`}
	rev = revision(call("locale.patch", patch))
	exported := call("locale.export", agent.Args{"file": table, "format": "json"}).Text
	if !strings.Contains(exported, "Радар") || !strings.Contains(exported, "heading") {
		t.Fatal("missing translation")
	}
	merge := agent.Args{"file": table, "revision": rev, "format": "json", "baseline": exported, "text": strings.Replace(exported, "Радар", "Антенна", 1), "dry-run": true}
	preview := call("locale.import", merge)
	if !preview.DryRun || len(preview.Changes) != 1 || revision(preview) != rev {
		t.Fatalf("diff %+v", preview.Changes)
	}
	delete(merge, "dry-run")
	if revision(call("locale.import", merge)) == rev {
		t.Fatal("unchanged revision")
	}
	if !strings.Contains(call("locale.export", agent.Args{"file": table, "format": "csv"}).Text, "Антенна") {
		t.Fatal("translation not committed")
	}
}
