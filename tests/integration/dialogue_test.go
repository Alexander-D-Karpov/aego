package integration

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/core/rewind"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/modules/narrative"
	"go.akarpov.ru/aego/modules/savegame"
	"go.akarpov.ru/aego/modules/savegame/save"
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
	patch(t, path, "a7400000000000000000000000000001", "14000000000000000000000000000002",
		"screen=asset", `variables=[{name="radio.count" type="int" scope="global" default=0},
 {name="operator" type="string" scope="session" default="relay"},
 {name="granted" type="bool" scope="local" default=false}]
 screen=asset`,
		`text="radio.connect" once=true`, `text="radio.connect" once=true enabled={var="radio.count" op="eq" value=0} reason="radio.done"`,
		`to="received"`, `to="wait"`,
		`end "Reply received"`, `wait id="wait" { event="access" receive="granted" ticks=10 timeout={id="tooLate" to="quiet"} next={id="ack" to="access"}}
 branch id="access" { if={var="granted" op="eq" value=true} next={id="accepted" to="count"} otherwise={id="denied" to="quiet"} }
 add id="count" {var="radio.count" value=1 next={id="done" to="received"}}
 end "Reply received"`)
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
    var turnCount int
    var recordedReply bool

    func OnDialogue(run int, token int, phase string, point string) {
        if run != session || token != dialogue.Token(run) { return }
        if phase == "line" && point == "radio" {
            heard = dialogue.Text(run) == "radio.hail"
        }
        if phase == "choice" && dialogue.ChoiceText(run, 0) == "radio.connect" {
            offered = dialogue.Count(run)
        }
        if phase == "wait" {
            if dialogue.SignalInt(run, token, 0, "access", 1) { duplicate = true }
            dialogue.SignalBool(run, token, 0, dialogue.Event(run), true)
            if dialogue.SignalBool(run, token, 0, "access", false) { duplicate = true }
        }
        if phase == "end" {
            delivered = dialogue.Result(run) == "delivered"
            unanswered = dialogue.Result(run) == "offline"
        }
        turnCount = dialogue.HistoryCount(run)
        recordedReply = dialogue.HistoryAnswer(run, turnCount - 1) == "9007199254740993" && dialogue.HistoryText(run, turnCount - 1) == "radio.connect" && dialogue.HistorySpeaker(run, 0) == ""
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
		for range 8 {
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
	if s.field("turnCount").Int() != 1 || s.field("recordedReply").Bool() {
		t.Fatal("expected a single operator line")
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
		if count, ok := service.Global("radio.count"); !ok || count.Kind != aetext.VInt || count.Int != 1 {
			t.Fatal("wrong shared progress", count)
		}
		if s.field("replies").Int() != 1 || !s.field("delivered").Bool() || s.field("duplicate").Bool() {
			t.Fatal("expected exactly one acknowledged message")
		}
		if s.field("turnCount").Int() != 2 || !s.field("recordedReply").Bool() {
			t.Fatal("expected a single accepted reply")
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
	broken.Global = append(broken.Global, aetext.Field{Name: "radio.count", Value: aetext.String("bad")})
	if err = service.Apply(broken); err == nil || hash() != after {
		t.Fatal("malformed saved facts changed live state", err)
	}
	check()
	broken.Global = broken.Global[:len(broken.Global)-1]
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
		if s.field("turnCount").Int() != 1 || s.field("recordedReply").Bool() {
			t.Fatal("restored a future reply")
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

func TestDialogueExamplesInBothLanguages(t *testing.T) {
	for _, suffix := range []string{"", ".ru"} {
		src, err := os.ReadFile("../../modules/narrative/res/docs/api" + suffix + ".md")
		if err != nil {
			t.Fatal(err)
		}
		parts := strings.Split(string(src), "```aetext\n")
		if len(parts) < 2 {
			t.Fatal("example missing")
		}
		for _, part := range parts[1:] {
			data, _, ok := strings.Cut(part, "```")
			if !ok {
				t.Fatal("example not terminated")
			}
			doc, err := dialogue.Parse([]byte(data), "api"+suffix+".md")
			if err != nil {
				t.Fatal(err)
			}
			g := doc.Graph()
			store := savegame.Of(startStation(t).world)
			r, err := g.StartWith("start", 1, 1, 0, store, nil)
			if err != nil || r.Choose(r.Ticket(), "yes") != nil || r.Result() != "accept" {
				t.Fatal(err)
			}
			v, ok := store.Global("station.fuses")
			if !ok || v.Int != 0 {
				t.Fatal("example did not consume the fuse")
			}
			r, err = g.StartWith("start", 2, 2, 0, store, nil)
			if err != nil || r.Choose(r.Ticket(), "yes") != dialogue.ErrOption || r.Choose(r.Ticket(), "no") != nil {
				t.Fatal("second attempt", err)
			}
		}
	}
}
