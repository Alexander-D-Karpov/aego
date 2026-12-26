package integration

import (
	"os"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/modules/narrative"
)

const actionGraph = `dialogue version=1 {
 entry id="call" {name="start" next={id="offer" to="request"}}
 action id="request" { command="relay" argument="north"
  next={id="yes" to="ok"} failed={id="no" to="off"} }
 end id="ok" {result="opened"}
 end id="off" {result="offline"}
}`

func writeActionGraph(t *testing.T, root, src string) {
	t.Helper()
	full := filepath.Join(root, "assets/radio.aedialogue")
	if err := os.WriteFile(full, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full+".meta", []byte(`meta version=1 {
 id="15000000000000000000000000000001"
 importer="dialogue"
 importerVersion=1
 settings {}
}`), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestRemovedDialogueHandler(t *testing.T) {
	root := copyExample(t, "ui-coop")
	writeActionGraph(t, root, actionGraph)
	path := filepath.Join(root, "scripts/demo/console.aes")
	const command = `func OnDialogueCommand(run int, token int, name string, argument string) {
        if name == "relay" && argument == "north" {
            handled++
            waiting = run
            pending = token
        }
    }`
	patch(t, path, "import (", `import (
    "aego/dialogue"`, "var moves int", `var moves int
    var handled int
    var waiting int
    var pending int
    var ended int
    var stale bool
    var legacy int
    func OldReply() { legacy++ }
    func OnDialogue(run int, token int, phase string, point string) {
        if phase == "end" { ended++ }
    }
    `+command)
	s := openStationAt(t, root, 60)
	graph, ok := s.app.Pipeline.Lookup("assets/radio.aedialogue")
	if !ok {
		t.Fatal("missing graph")
	}
	svc := narrative.Of(s.world)
	id, err := svc.Start(s.root, graph, "start", 0)
	if err != nil {
		t.Fatal(err)
	}
	for range 6 {
		s.step()
	}
	old, ok := s.app.Scripts.Method(s.root, "OldReply", 0)
	if !ok || s.field("handled").Int() != 1 || s.field("waiting").Int() != id {
		t.Fatal("initial command", ok, s.field("handled"))
	}
	patch(t, path, command, `func Reloaded() {
        stale = dialogue.Resolve(waiting, pending, true)
    }`, "func OldReply()", "func NewReply()")
	s.app.Workspace.Changed([]string{path})
	if _, _, err := s.app.Pipeline.Scan(); err != nil {
		t.Fatal(err)
	}
	batch, err := s.app.Pipeline.ImportAll()
	if err != nil || len(batch.Failed) != 0 || len(batch.Imported) == 0 {
		t.Fatalf("hot reload %+v %v", batch, err)
	}
	if err = s.app.Loader.Swap(batch.Imported, s.app.Pipeline.Artifacts()); err != nil {
		t.Fatal(err)
	}
	for range 8 {
		s.step()
	}
	if s.app.Scripts.Generation() == old.Gen || s.app.Scripts.CallMethod(&old, nil) || s.field("legacy").Int() != 0 {
		t.Fatal("stale method ran")
	}
	o, ok := svc.Observe(graph, 0)
	if !ok || o.State.Phase != dialogue.End || o.State.Node != "off" || s.field("stale").Bool() || s.field("ended").Int() != 1 || s.field("handled").Int() != 1 {
		t.Fatalf("handler loss: phase=%v node=%v stale=%t ends=%d", o.State.Phase, o.State.Node, s.field("stale").Bool(), s.field("ended").Int())
	}
}
