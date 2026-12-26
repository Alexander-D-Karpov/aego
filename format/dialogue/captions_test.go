package dialogue

import (
	"slices"
	"strings"
	"testing"

	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/captions"
)

func TestPreparedCaptions(t *testing.T) {
	d, err := Parse(fixture(t), "relay")
	if err != nil {
		t.Fatal(err)
	}
	doc := d.Source()
	line := doc.Blocks[1]
	id := identity(line)
	cues := []captions.Cue{{ID: "first", Key: "radio.request", Start: 0, End: 12000, Speaker: "radio.mira", Style: "start", Region: "top", Clip: "take01", Priority: -7}, {ID: "noise", Key: "radio.bell", Sound: true, Start: 1, End: 10000}}
	tr, err := captions.Prepare(cues)
	if err != nil {
		t.Fatal(err)
	}
	if err := SetCaptions(line, tr); err != nil {
		t.Fatal(err)
	}
	authored, err := Parse(aetext.Write(doc), "relay")
	if err != nil {
		t.Fatal(err)
	}
	g, err := Decode(authored.Binary(), "relay")
	if err != nil || g.LogicRevision() != d.Graph().LogicRevision() || g.Revision() == d.Graph().Revision() || !slices.Equal(g.Captions(id).Cues(), cues) {
		t.Fatal(err)
	}
	var refs []string
	authored.VisitKeys(func(owner, field, key string) {
		if owner == id && strings.HasPrefix(field, "captions.") {
			refs = append(refs, key)
		}
	})
	if !slices.Equal(refs, []string{"radio.request", "radio.mira", "radio.bell"}) {
		t.Fatal(refs)
	}
	for _, bad := range []string{`region="bottom"`, `region="middle"`, `region=3`, `priority=3`, `priority=2147483650`, `unexpected=true`} {
		src := strings.Replace(string(aetext.Write(doc)), `region="top"`, bad, 1)
		if _, err := Parse([]byte(src), "bad"); err == nil {
			t.Error("accepted", bad, src)
		}
	}
}
