package dialogue

import (
	"strings"
	"testing"
)

const actor = `speakers=[{id="mira" name="radio.operator" position="right" mirror=true portraits=[
 {emotion="neutral" sprite=asset("a7400000000000000000000000000004")},
 {emotion="alert" sprite=asset("a7400000000000000000000000000002") clip=asset("a7400000000000000000000000000003")}
 ]}]`

func withCast(t *testing.T) string {
	s := strings.Replace(string(fixture(t)), "screen=", actor+"\n  screen=", 1)
	return strings.Replace(s, `text="radio.hail"`, `speaker="mira" emotion="alert" text="radio.hail"`, 1)
}

func TestSpeakerPresentationAndSave(t *testing.T) {
	base, err := Parse(fixture(t), "radio")
	if err != nil {
		t.Fatal(err)
	}
	orig, err := base.Graph().Start("start", 7, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	state := orig.Snapshot()
	d, err := Parse([]byte(withCast(t)), "radio")
	if err != nil {
		t.Fatal(err)
	}
	g, err := Decode(d.Binary(), "radio")
	if err != nil {
		t.Fatal(err)
	}
	if g.LogicRevision() != base.Graph().LogicRevision() || g.Revision() == base.Graph().Revision() {
		t.Fatal("speaker change invalidated a save or retained old preview")
	}
	if deps := g.Dependencies(); len(deps) != 4 || deps[0] != g.Screen() || deps[3].Lo != 4 {
		t.Fatal(deps)
	}
	r, err := g.Restore(state, 2)
	if err != nil {
		t.Fatal(err)
	}
	p := r.CurrentLine()
	if p.SpeakerID != "mira" || p.NameKey != "radio.operator" || p.Position != "right" || !p.Mirror || p.Emotion != "alert" || p.LineID != "radio" || p.TextKey != r.Text() || p.Portrait.Sprite.Lo != 2 || p.Portrait.Animation.Lo != 3 {
		t.Fatal(p)
	}
	if err = r.Advance(r.Ticket()); err != nil || r.CurrentLine() != (Presentation{}) {
		t.Fatal("portrait retained after line", err)
	}
	changed := strings.Replace(withCast(t), `speaker="mira" emotion="alert"`, `speaker="mira" emotion="tired"`, 1)
	d, err = Parse([]byte(changed), "radio")
	if err != nil {
		t.Fatal(err)
	}
	r, err = d.Graph().Restore(state, 3)
	if err != nil {
		t.Fatal(err)
	}
	p = r.CurrentLine()
	if len(d.Graph().Warnings()) != 1 || p.Emotion != "neutral" || p.Portrait.Sprite.Lo != 4 || !p.Portrait.Animation.IsZero() {
		t.Fatal(d.Graph().Warnings(), p)
	}
}

func TestSpeakerRejectsInvalidCast(t *testing.T) {
	for _, swap := range [][2]string{
		{`id="mira"`, `id="other"`}, {`emotion="neutral"`, `emotion="missing"`}, {`emotion="neutral"`, `emotion="alert"`},
		{`position="right"`, `position="top"`}, {`mirror=true`, `mirror=1`}, {`clip=asset("a7400000000000000000000000000003")`, `clip="clip"`},
		{`speaker="mira"`, `speaker=1`}, {`speaker="mira"`, ""}, {`name="radio.operator"`, `name=""`}, {`id="mira"`, `id="mira" name="mirror"},{id="mira"`},
	} {
		data := strings.Replace(withCast(t), swap[0], swap[1], 1)
		if _, err := Parse([]byte(data), "radio"); err == nil {
			t.Error(swap)
		}
	}
}
