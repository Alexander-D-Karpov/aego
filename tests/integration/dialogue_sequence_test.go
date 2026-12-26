package integration

import (
	"os"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/modules/narrative"
)

func TestDialogueScreening(t *testing.T) {
	root := copyExample(t, "ui-coop")
	read := func(ext string) []byte {
		t.Helper()
		b, err := os.ReadFile(filepath.Join("../../examples/story-relay", "screening."+ext))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	write := func(rel string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, rel), data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	writeActionGraph(t, root, string(read("aedialogue")))
	write("scripts/demo/screening.aes", read("aes"))
	write("assets/screening.aesequence", read("aesequence"))
	write("assets/screening.aesequence.meta", []byte(`meta version=1 {
      id="15e10000000000000000000000000002"
      importer="sequence"
      importerVersion=1
      settings {}
    }`))
	patch(t, filepath.Join(root, "scenes/main.aescene"), `script "station.demo.Console"`, `script "station.demo.Screening" enabled=true {} script "station.demo.Console"`)
	app := openAt(t, root)
	s := narrative.Of(app.Engine.MainWorld())
	host := app.Scene.Find(app.Scene.Root(), "Console")
	graph, ok := app.Pipeline.Lookup("assets/radio.aedialogue")
	if !ok || s == nil || host.IsZero() {
		t.Fatal("missing receiver")
	}
	step := func(n int) {
		t.Helper()
		for range n {
			if !app.Engine.Step(app.Driver()) || len(app.Scripts.Faults()) > 0 {
				t.Fatal(app.Scripts.Faults(), app.Engine.Err())
			}
		}
	}
	step(5)
	for _, cancel := range []bool{false, true} {
		run, err := s.Start(host, graph, "start", 0)
		if err != nil {
			t.Fatal(err)
		}
		step(70)
		guest, ok := s.Observe(graph, 1)
		if !ok || guest.State.Node != "listen" {
			t.Fatal("no guest", guest)
		}
		q, ok := s.Prompt(host, guest.State.Run)
		if !ok || q.Player != 1 || q.Text != "relay.ready" || s.Advance(host, q.Run, q.Token, 0) {
			t.Fatal(q)
		}
		want := "connected"
		if cancel {
			want = "offline"
			if !s.Cancel(host, q.Run, q.Token) {
				t.Fatal("cancel")
			}
		} else if !s.Advance(host, q.Run, q.Token, 1) {
			t.Fatal("advance")
		}
		step(90)
		if p, ok := s.Prompt(host, run); !ok || p.Result != want {
			t.Fatalf("screening ended with %+v, want %s", p, want)
		}
	}
}
