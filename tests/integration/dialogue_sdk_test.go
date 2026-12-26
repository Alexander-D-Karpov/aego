package integration

import (
	"os"
	"path/filepath"
	"testing"

	relay "go.akarpov.ru/aego/examples/story-relay"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/sdk"
)

func TestDialogueProjectSDK(t *testing.T) {
	read := func(file string) []byte {
		t.Helper()
		b, err := os.ReadFile(filepath.Join("../../examples/story-relay", file))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	graph := read("relay.aedialogue")
	for _, tc := range []struct {
		charge int64
		linked bool
		expect string
	}{{2, true, "off"}, {3, false, "off"}, {3, true, "ok"}} {
		state, err := relay.Preview(graph, tc.charge, tc.linked)
		if err != nil || state.Phase != dialogue.End || state.Node != tc.expect {
			t.Fatal("preview", tc, state, err)
		}
	}
	root := copyExample(t, "ui-coop")
	writeActionGraph(t, root, string(graph))
	if err := os.WriteFile(filepath.Join(root, "scripts/demo/receiver.aes"), read("receiver.aes"), 0644); err != nil {
		t.Fatal(err)
	}
	patch(t, filepath.Join(root, "scenes/main.aescene"), `script "station.demo.Console"`, `script "station.demo.Receiver" enabled=true {} script "station.demo.Console"`)
	app := openAt(t, root, relay.Modules()...)
	world := app.Engine.MainWorld()
	svc := sdk.NarrativeOf(&sdk.Context{World: world})
	owner := app.Scene.Find(app.Scene.Root(), "Console")
	gate := app.Scene.Create(app.Scene.Root(), "Switch")
	app.Scene.Flush()
	step := func(n int) {
		t.Helper()
		for range n {
			if !app.Engine.Step(app.Driver()) || len(app.Scripts.Faults()) != 0 {
				t.Fatal(app.Scripts.Faults())
			}
		}
	}
	step(4)
	id, ok := app.Pipeline.Lookup("assets/radio.aedialogue")
	if !ok || svc == nil || owner.IsZero() {
		t.Fatal("missing station")
	}
	ref := sdk.DialogueRef{ID: id}
	if _, err := svc.Begin(owner, ref, "start", 0, sdk.DialogueInt("powered", 1)); err == nil {
		t.Fatal("invalid parameter type")
	}
	run, err := svc.Begin(owner, ref, "start", 0, sdk.DialogueBool("powered", true))
	if err != nil {
		t.Fatal(err)
	}
	p, ok := svc.Prompt(owner, run)
	if !ok || p.Command != "relay" || svc.Resolve(gate, run, p.Token, true) || svc.Resolve(owner, run, p.Token, true) {
		t.Fatal("foreign or premature resolution", p)
	}
	step(14)
	got, ok := svc.Prompt(owner, run)
	if !ok || got.Result != "opened" || got.Phase != "end" || app.Scene.Local(gate).Rotation != 1.5 {
		t.Fatal("extension", got, app.Scene.Local(gate))
	}
	inst, ok := app.Scripts.InstanceOf(owner, "station.demo.Receiver")
	if !ok {
		t.Fatal("script owner missing")
	}
	if waiting, ok := app.Scripts.Field(inst, "armed"); !ok || !waiting.Bool() {
		t.Fatal("completion was already done on dispatch")
	}
	if early, ok := app.Scripts.Field(inst, "early"); !ok || early.Bool() {
		t.Fatal("resumed before command completed")
	}
	for _, field := range []string{"count", "completed", "resumed", "duplicate"} {
		v, ok := app.Scripts.Field(inst, field)
		if !ok || field == "duplicate" && v.Bool() || field != "duplicate" && v.Int() != 1 {
			t.Errorf("%s = %v", field, v)
		}
	}
}
