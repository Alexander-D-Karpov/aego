package dialogue

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"go.akarpov.ru/aego/format/aetext"
)

func fixture(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/relay.aedialogue")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestPreparedGraph(t *testing.T) {
	src := fixture(t)
	doc, err := Parse(src, "relay")
	if err != nil {
		t.Fatal(err)
	}
	source := doc.Source()
	source.Blocks[0].Label = "Renamed"
	source.Blocks[0].RemoveField("position")
	source.Blocks[0], source.Blocks[5] = source.Blocks[5], source.Blocks[0]
	if bytes.Contains(doc.Text(), []byte("Renamed")) {
		t.Fatal("source leaked")
	}
	moved, err := Parse(append([]byte("\n"), bytes.Replace(src, []byte("24,60"), []byte("-24,59"), 1)...), "moved")
	if err != nil || !bytes.Equal(doc.Binary(), moved.Binary()) {
		t.Fatal("placement changed runtime", err)
	}
	reloaded, err := Parse(aetext.Write(source), "reordered")
	if err != nil || !bytes.Equal(doc.Binary(), reloaded.Binary()) {
		t.Fatal("cosmetic changes leaked", err)
	}
	b := doc.Binary()
	graph, err := Decode(b, "relay")
	if err != nil || graph.Revision() != doc.Graph().Revision() {
		t.Fatal("runtime mismatch", err)
	}
	if len(graph.Dependencies()) != 1 || graph.Screen().String() != "a7400000000000000000000000000001" {
		t.Fatal("lost screen")
	}
	o := graph.nodes[graph.index["reply"]].options
	if len(o) != 2 || o[0].id != "9007199254740993" || o[1].id != "silent" || !o[0].once {
		t.Fatal("choice precision or order")
	}
	b[len(b)-1] ^= 1
	if _, err = Decode(b, "bad"); err == nil {
		t.Fatal("bad checksum")
	}
	if bytes.Equal(b, doc.Binary()) {
		t.Fatal("payload leaked")
	}
}

func TestInvalidSource(t *testing.T) {
	src := string(fixture(t))
	for _, m := range [][2]string{
		{"version=1", "version=4"}, {"once=true", "once=1"}, {"once=true", "once=true once=true"},
		{"24,60", "999999999,60"}, {"24,60", "true,0"}, {"to=\"radio\"", "to=\"deleted\""},
		{"id=\"mute\"", "id=\"reply\""}, {"id=\"mute\"", "id=\"sent\""},
		{"id=\"silent\"", "id=\"relay\""}, {"choice ", "invented "},
		{"next={id=\"sent\"", "typo={id=\"sent\""}, {"fallback=", "noFallback="},
		{"entry ", "jump "}, {"end \"Silence\" id=\"quiet\" { result=\"offline\"", "jump id=\"quiet\" { next={id=\"circle\" to=\"quiet\"}"},
	} {
		bad := strings.Replace(src, m[0], m[1], 1)
		if bad == src {
			t.Fatal("unused negative control", m)
		}
		if _, err := Parse([]byte(bad), "relay"); err == nil || !strings.Contains(err.Error(), "relay") {
			t.Fatal("missing diagnostic", m, err)
		}
	}
}

func TestDialogueChoiceMigration(t *testing.T) {
	doc, err := Parse(fixture(t), "relay")
	if err != nil {
		t.Fatal(err)
	}
	old := doc.Graph()
	r, err := old.Start("start", 2, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Advance(r.Ticket()); err != nil {
		t.Fatal(err)
	}
	pending := r.Snapshot()
	chosen, _ := r.Offer(0)
	n := doc.Source()
	n.Blocks[0].SetField("name", aetext.String("renamed"))
	n.Blocks[1].SetField("text", aetext.String("radio.arrival"))
	opts := n.Blocks[2].Blocks
	opts[0], opts[1] = opts[1], opts[0]
	next, err := Parse(aetext.Write(n), "reordered")
	if err != nil {
		t.Fatal(err)
	}
	active, err := Decode(next.Binary(), "game")
	if err != nil || active.Revision() == old.Revision() || active.LogicRevision() != old.LogicRevision() {
		t.Fatal("lost identity", err)
	}
	resumed, err := active.Restore(pending, 3)
	if err != nil {
		t.Fatal(err)
	}
	now, _ := resumed.Offer(1)
	if chosen != now {
		t.Fatal("wrong stable choice")
	}
	if err = resumed.Choose(resumed.Ticket(), chosen.ID); err != nil || resumed.Phase() != Command {
		t.Fatal("wrong branch", err)
	}
	opts[1].SetField("once", aetext.Bool(false))
	incompatible, err := Parse(aetext.Write(n), "new rule")
	if err != nil || incompatible.Graph().LogicRevision() == old.LogicRevision() {
		t.Fatal("a change in semantics was ignored", err)
	}
}
