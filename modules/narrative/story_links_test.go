package narrative

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/format/sequence"
	"go.akarpov.ru/aego/modules/savegame/save"
	"go.akarpov.ru/aego/scene"
)

const crossGraph = `dialogue version=1 {
 entry id="start" {name="start" next={id="startCall" to="sub"}}
 call id="sub" {entry="operation" next={id="resume" to="exit"}}
 entry id="operation" {name="act" next={id="ask" to="launch"}}
 action id="launch" {command="movie" sequence=asset("00000000000000000000000000000002")
    next={id="yes" to="out"} failed={id="no" to="out"}}
 return id="out" {}
 entry id="status" {name="renamed" next={id="speak" to="greet"}}
 line id="greet" {text="relay.ready" next={id="answer" to="exit"}}
 end id="exit" {result="ready"}
}`
const crossFilm = `sequence version=1 {
 duration=70560000 fps=30
 marker id="radio" {kind="request" at=0 target="status" dialogue=asset("00000000000000000000000000000001")}
}`

type storyBank struct {
	asset.Resolver
	asset.DataSource
	graph, film []byte
}

func (b *storyBank) Dialogue(id ids.AssetID) ([]byte, bool) {
	return b.graph, id == (ids.AssetID{Lo: 1})
}
func (b *storyBank) Sequence(id ids.AssetID) ([]byte, bool) {
	return b.film, id == (ids.AssetID{Lo: 2})
}

func TestStoryWaitChain(t *testing.T) {
	gID, fID := ids.AssetID{Lo: 1}, ids.AssetID{Lo: 2}
	doc, err := dialogue.Parse([]byte(crossGraph), "incoming")
	if err != nil {
		t.Fatal(err)
	}
	compile := func(entry string) *sequence.Document {
		t.Helper()
		film, err := sequence.Parse([]byte(strings.Replace(crossFilm, "status", entry, 1)), "bridge")
		if err != nil {
			t.Fatal(err)
		}
		return film
	}
	normal := compile("status")
	if !slices.Equal(doc.Graph().Dependencies(), []ids.AssetID{fID}) || !slices.Equal(normal.Program().Dependencies(), []ids.AssetID{gID}) {
		t.Fatal("missing dependency")
	}
	bank := &storyBank{graph: doc.Binary(), film: normal.Binary()}
	sc := scene.New(scene.NewTypes(schema.NewRegistry()), bank, scene.Options{})
	host := sc.CreateWithID(sc.Root(), "Receiver", ids.NodeID{Lo: 9})
	sc.Flush()
	sc.UpdateTransforms()
	w := engine.NewWorld("radio")
	s := &Service{sc: sc, world: w, module: New()}
	w.SetService(ServiceID, s)
	w.SetService(persistence.ServiceID, &scriptFacts{})
	for _, entry := range []string{"start", "missing"} {
		broken := compile(entry)
		bank.film = broken.Binary()
		check := func(err error) {
			t.Helper()
			if err == nil || !strings.Contains(err.Error(), "radio") || !strings.Contains(err.Error(), entry) || entry == "start" && (!strings.Contains(err.Error(), "launch") || !strings.Contains(err.Error(), "cyclic wait")) {
				t.Fatalf("expected diagnostic for entry %s and marker radio: %v", entry, err)
			}
		}
		check(CheckDialogueLinks(doc.Graph(), gID, bank))
		_, err := LinkSequence(broken.Program(), fID, bank)
		check(err)
		for _, problems := range [][]string{storyProblems(t, bank, gID, fID, true), storyProblems(t, bank, gID, fID, false)} {
			if len(problems) != 1 || !strings.Contains(problems[0], "radio") {
				t.Fatal(problems)
			}
		}
		_, err = s.Start(host, gID, "start", 0)
		check(err)
		_, err = s.PlaySequence(host, fID, "station", "1", nil)
		check(err)
		if s.runs != 0 || s.director.last != 0 {
			t.Fatal("failed preflight mutated world")
		}
	}
	bank.film = normal.Binary()
	if err := CheckDialogueLinks(doc.Graph(), gID, bank); err != nil {
		t.Fatal(err)
	}
	action, err := s.Start(host, gID, "start", 0)
	if err != nil {
		t.Fatal(err)
	}
	req, ok := s.Prompt(host, action)
	if !ok || req.Sequence.ID != fID || req.Command != "movie" {
		t.Fatal(req)
	}
	film, err := s.PlaySequence(host, req.Sequence.ID, "station", "1", nil)
	if err != nil {
		t.Fatal(err)
	}
	next := func() int64 {
		s.stepSequences(1.0 / 60)
		return s.showing(host, film).token
	}
	token := next()
	if token == 0 {
		t.Fatal("missing request")
	}
	if _, err := s.StartRequestedDialogue(host, film, token, 0); err == nil {
		t.Fatal("busy player")
	}
	if _, err := s.StartRequestedDialogue(host, film, token+1, 1); err == nil {
		t.Fatal("stale token")
	}
	child, err := s.StartRequestedDialogue(host, film, token, 1)
	if err != nil {
		t.Fatal(err)
	}
	msg, ok := s.Prompt(host, child)
	if !ok || msg.Text != "relay.ready" || msg.Player != 1 || s.ControlSequence(host, film, token, "accept", "") {
		t.Fatal("wrong question or early answer", msg)
	}
	snapshot := saveMovie(t, s)
	talks := &aetext.Node{Head: "narrative"}
	sec := saveSection{}
	if err := sec.Save(w, save.NewWriter(talks, movieRefs{sc})); err != nil {
		t.Fatal(err)
	}
	checkpoint := s.Capture(nil)
	if !s.ControlSequence(host, film, 0, "cancel", "") {
		t.Fatal("cancel")
	}
	next()
	if end, _ := s.Prompt(host, child); end.Phase != "cancelled" {
		t.Fatal(end)
	}
	s.Restore(checkpoint)
	if _, err := s.StartRequestedDialogue(host, film, token, 2); err == nil {
		t.Fatal("rewind duplicated request")
	}
	if err := sec.Load(w, save.NewReader(talks, movieRefs{sc})); err != nil {
		t.Fatal(err)
	}
	if err := loadMovie(s, snapshot); err != nil {
		t.Fatal(err)
	}
	newer := next()
	if newer <= token || s.showing(host, film).dialogueRun != child {
		t.Fatal("lost link", token, newer)
	}
	if _, err := s.StartRequestedDialogue(host, film, newer, 2); err == nil {
		t.Fatal("duplicate start after restore")
	}
	msg, _ = s.Prompt(host, child)
	if !s.Advance(host, child, msg.Token, 1) {
		t.Fatal("no reply", msg)
	}
	ended, _ := s.Prompt(host, child)
	if ended.Result != "ready" || s.ControlSequence(host, film, token, "accept", "") || !s.ControlSequence(host, film, newer, "accept", "") {
		t.Fatal(ended)
	}
	for range 65 {
		next()
	}
	if state, ok := s.SequenceState(host, film); !ok || state.Phase != sequence.Completed {
		t.Fatal(state)
	}
}

func storyProblems(t *testing.T, bank *storyBank, graph, film ids.AssetID, checkGraph bool) []string {
	t.Helper()
	check := &module.AssetCheck{Data: bank, ID: graph, Source: bank.graph}
	fn := validate
	if !checkGraph {
		fn = validateSequence
		check.ID = film
		check.Source = bank.film
	}
	var messages []string
	for _, p := range fn(check) {
		if !p.BlocksPlay || p.Subject.Asset != check.ID {
			t.Fatal(p)
		}
		messages = append(messages, p.Message)
	}
	return messages
}

type waitBank map[ids.AssetID][]byte

func (b waitBank) Dialogue(id ids.AssetID) ([]byte, bool) { v, ok := b[id]; return v, ok }
func (b waitBank) Sequence(id ids.AssetID) ([]byte, bool) { v, ok := b[id]; return v, ok }

func TestStoryWaitDepth(t *testing.T) {
	id := func(n int) ids.AssetID { return ids.AssetID{Lo: uint64(n)} }
	bank := waitBank{}

	for i := 1; i <= sequence.MaxDepth+1; i++ {
		action := ""
		if i > 1 {
			action = fmt.Sprintf(`action id="launch" {command="view" sequence=asset("%s") next={id="go" to="end"} failed={id="no" to="end"}}`, id(i-1).String())
		}
		dst := "launch"
		if i == 1 {
			dst = "end"
		}
		g, err := dialogue.Parse([]byte(fmt.Sprintf(`dialogue version=1 {
            entry id="step" {name="step" next={id="first" to="%s"}}
            %s
            end id="end" {result="ok"}
        }`, dst, action)), "step")
		if err != nil {
			t.Fatal(err)
		}
		bank[id(30+i)] = g.Binary()
		markers := fmt.Sprintf(`marker id="call" {at=1 kind="request" target="step" dialogue=asset("%s")}`, id(30+i).String())
		if i > 2 {
			markers += fmt.Sprintf(` marker id="short" {at=0 kind="request" target="step" dialogue=asset("%s")}`, id(30+i-1).String())
		}
		q, err := sequence.Parse([]byte("sequence version=1 {duration=100 fps=30 "+markers+"}"), "film")
		if err != nil {
			t.Fatal(err)
		}
		last := q.Program()
		bank[id(i)] = q.Binary()
		_, err = LinkSequence(last, id(i), bank)
		if i <= sequence.MaxDepth && err != nil || i > sequence.MaxDepth && (err == nil || !strings.Contains(err.Error(), "story wait limit")) {
			t.Fatalf("depth %d: %v", i, err)
		}
	}
}
