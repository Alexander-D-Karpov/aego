package dialogue

import (
	"strings"
	"testing"
)

func TestPresenterContract(t *testing.T) {
	src := string(fixture(t))
	old, err := Parse([]byte(src), "old")
	if err != nil {
		t.Fatal(err)
	}
	roles := `presenter={message="body" advance="next" answers=["yes","no"]}`
	src = strings.Replace(src, "screen=", roles+" screen=", 1)
	doc, err := Parse([]byte(src), "presenter")
	if err != nil {
		t.Fatal(err)
	}
	g, err := Decode(doc.Binary(), "compiled")
	if err != nil || g.LogicRevision() != old.Graph().LogicRevision() {
		t.Fatal("roles changed save compatibility", err)
	}
	p, ok := g.Presenter()
	if !ok || p.Advance != "next" || len(p.Answers) != 2 {
		t.Fatal(p)
	}
	p.Answers[0] = "edit"
	if check, _ := g.Presenter(); check.Answers[0] != "yes" {
		t.Fatal("mutated template")
	}
	for _, bad := range []string{`"no"`, `"yes","yes"`, `"next","no"`, `"body","no"`, `"no",false`} {
		if _, err := Parse([]byte(strings.Replace(src, `"yes","no"`, bad, 1)), "bad"); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}
