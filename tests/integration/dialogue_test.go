package integration

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"aego/contracts/persistence"
	"aego/core/rewind"
	"aego/format/aetext"
	"aego/modules/narrative"
	"aego/modules/savegame"
	"aego/save"
)

func TestDialogueChoiceSaveAndCommands(t *testing.T) {
	root := copyExample(t, "ui-coop")
	relay, err := os.ReadFile("../../format/dialogue/testdata/relay.aedialogue")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "assets/relay.aedialogue")
	if err = os.WriteFile(path, relay, 0644); err != nil {
		t.Fatal(err)
	}
	patch(t, path, "a7400000000000000000000000000001", "14000000000000000000000000000002")
	if err = os.WriteFile(path+".meta", []byte(`meta version=1 {
 id="15000000000000000000000000000001"
 importer="dialogue"
 importerVersion=1
 settings {}
}
`), 0644); err != nil {
		t.Fatal(err)
	}
	patch(t, filepath.Join(root, "scenes/main.aescene"), "StationVoice=", `Graph=asset("15000000000000000000000000000001") StationVoice=`)
	patch(t, filepath.Join(root, "scripts/demo/console.aes"), "import (", `import (
    "aego/dialogue"`, "var presses int", `var presses int
    @export var Graph AssetRef<Dialogue>
    @persist var session int
    @persist var replies int
    @persist var delivered bool
    @persist var heard bool
    @persist var unanswered bool
    @persist var offered int
    var ticket int
    var duplicate bool

    func OnDialogue(run int, token int, phase string, point string) {
        if run != session || token != dialogue.Token(run) { return }
        if phase == "line" && point == "radio" {
            heard = dialogue.Text(run) == "radio.hail"
        }
        if phase == "choice" && dialogue.ChoiceText(run, 0) == "radio.connect" {
            offered = dialogue.Count(run)
        }
        if phase == "end" {
            delivered = dialogue.Result(run) == "delivered"
            unanswered = dialogue.Result(run) == "offline"
        }
        ticket = token
    }

    func OnDialogueCommand(run int, token int, command string, argument string) {
        if command == "relay" && argument == "operator" {
            if dialogue.Resolve(run, token, true) { replies += 1 }
            duplicate = dialogue.Resolve(run, token, true)
        }
    }`, "lastCommand = sequence", `lastCommand = sequence
        if session == 0 {
            session = dialogue.Start(Graph, "start", player)
            return
        }
        if dialogue.Phase(session) == "line" {
            dialogue.Advance(session, ticket, player)
            return
        }
        if dialogue.Phase(session) == "choice" {
            index := 0
            if action == "left" { index = 1 }
            answer := dialogue.ChoiceID(session, index)
            if dialogue.Choose(session, ticket, player, answer) { offered = 0 }
            duplicate = dialogue.Choose(session, ticket, player, answer)
            return
        }`)
	s := openStationAt(t, root, 60)
	store := save.NewStore(t.TempDir())
	s.app.Engine.SetService(persistence.StoreID, store)
	service := savegame.Of(s.world)
	tap := func(id uint64) {
		t.Helper()
		s.tap(id)
		for range 4 {
			s.step()
		}
	}
	tap(4)
	if !s.field("heard").Bool() {
		t.Fatal("line did not reach its owner")
	}
	tap(4)
	if s.field("offered").Int() != 2 {
		t.Fatal("expected two answers")
	}
	ticket := s.field("ticket").Int()
	savedTicket := ticket
	narr := narrative.Of(s.world)
	hash := func() [32]byte { h := rewind.NewHasher(); narr.Hash(h); return h.Sum() }
	before := hash()
	key := narr.Capture(nil)
	if err = service.Save("choice"); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); !store.Exists("choice"); {
		if time.Now().After(deadline) {
			t.Fatal("save stalled")
		}
		s.step()
		time.Sleep(time.Millisecond)
	}
	check := func() {
		t.Helper()
		if s.field("replies").Int() != 1 || !s.field("delivered").Bool() || s.field("duplicate").Bool() {
			t.Fatal("expected exactly one acknowledged message")
		}
	}
	tap(4)
	check()
	after := hash()
	if before == after {
		t.Fatal("hash lost phase change")
	}
	end := narr.Capture(nil)
	narr.Restore(key)
	if hash() != before {
		t.Fatal("restored dialogue hash differs")
	}
	narr.Restore(end)
	if hash() != after {
		t.Fatal("restored command hash differs")
	}
	broken, err := store.Load("choice")
	if err != nil {
		t.Fatal(err)
	}
	sec, ok := broken.Section(narrative.ID)
	if !ok {
		t.Fatal("missing graph section")
	}
	sec.Node.Blocks[0].SetField("logic", aetext.String("ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"))
	if err = service.Apply(broken); err == nil || hash() != after {
		t.Fatal("incompatible save changed the running world", err)
	}
	check()
	restore := func() {
		t.Helper()
		doc, e := store.Load("choice")
		if e != nil {
			t.Fatal(e)
		}
		if e = service.Apply(doc); e != nil {
			t.Fatal(e)
		}
		for range 3 {
			s.step()
		}
		if s.field("ticket").Int() == ticket || s.field("offered").Int() != 2 || s.field("replies").Int() != 0 || s.field("delivered").Bool() {
			t.Fatal("invalid restored prompt")
		}
		ticket = s.field("ticket").Int()
	}
	restore()
	tap(3)
	if !s.field("unanswered").Bool() || s.field("replies").Int() != 0 {
		t.Fatal("declined message was delivered")
	}
	restore()
	tap(4)
	check()
	oldScene := s.app.Scene
	if err = service.Load("choice"); err != nil {
		t.Fatal(err)
	}
	for range 10 {
		if !s.app.Engine.Step(s.app.Driver()) || len(s.app.Scripts.Faults()) != 0 {
			t.Fatal("scene load failed", s.app.Scripts.Faults())
		}
	}
	fresh := s.app.Scene
	if fresh == oldScene || narrative.Of(s.world) == narr {
		t.Fatal("save did not reattach services")
	}
	inst, ok := s.app.Scripts.InstanceOf(fresh.Find(fresh.Root(), "Console"), "station.demo.Console")
	if !ok {
		t.Fatal("script missing")
	}
	id, ok := s.app.Scripts.Field(inst, "ticket")
	if !ok || id.Int() <= savedTicket {
		t.Fatal("restored an old ticket", id.Int(), savedTicket)
	}
	got, ok := s.app.Scripts.Field(inst, "offered")
	if !ok || got.Int() != 2 {
		t.Fatal("missing restored choices")
	}
}
