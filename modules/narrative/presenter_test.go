package narrative

import (
	"errors"
	"strings"
	"testing"

	"go.akarpov.ru/aego/contracts/dialogueui"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/scene"
)

type seatView struct {
	template *uidoc.Template
	seat     int
}

func (v *seatView) DialogueScreen(_ ids.NodeID, _ ids.AssetID, player int) (*uidoc.Template, error) {
	if v.seat != player {
		return nil, errors.New("wrong player")
	}
	return v.template, nil
}

func TestPresenterBeforeTransfer(t *testing.T) {
	d, err := dialogue.Parse([]byte(`dialogue version=1 {
 screen=asset("15000000000000000000000000000002")
 presenter={message="body" advance="read"}
 entry id="e" {name="start" next={id="enter" to="a"}}
 line id="a" {text="radio.hail" next={id="finish" to="b"}}
 end id="b" {result="complete"}
 }`), "seat")
	if err != nil {
		t.Fatal(err)
	}
	g := d.Graph()
	sc := scene.New(scene.NewTypes(schema.NewRegistry()), nil, scene.Options{})
	owner := sc.CreateWithID(sc.Root(), "presenter", ids.NodeID{Lo: 5})
	sc.Flush()
	s := &Service{sc: sc, world: engine.NewWorld("seats"), runs: 1, tokens: 1}
	if err := s.checkView(owner, g, 0); err == nil || !strings.Contains(err.Error(), "no presenter") {
		t.Fatal(err)
	}
	v := &seatView{seat: 0, template: &uidoc.Template{Items: []uidoc.Placement{
		{Element: uidoc.Element{Kind: "label", Name: "renamed", Bindings: []uidoc.Binding{{Source: "param", Path: "body", Target: "text"}}}},
		{Element: uidoc.Element{Kind: "button", Name: "custom", Action: "read", Control: uidoc.Control{ScriptEvent: uidoc.ScriptCommand}, Bindings: []uidoc.Binding{{Source: "param", Path: "caption", Target: "text"}, {Source: "param", Path: "id", Target: "payload"}}}},
	}}}
	s.world.SetView(dialogueui.ServiceID, dialogueui.View(v))
	if err := s.checkView(owner, g, 0); err != nil {
		t.Fatal(err)
	}
	r, err := g.Start("start", 1, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	s.sessions[0] = session{owner: owner, run: r, graph: g, token: 1}
	items := v.template.Items
	refuse := func() {
		t.Helper()
		if s.Transfer(owner, 1, 1, 0, 1) || s.tokens != 1 || s.sessions[0].run != r || s.sessions[1].run != nil {
			t.Fatal("invalid presenter took ownership")
		}
	}
	refuse()
	v.seat = 1
	v.template.Items = items[:1]
	refuse()
	v.template.Items = append(items, items[1])
	refuse()
	v.template.Items = items
	items[1].Element.Bindings[1].Target = "visible"
	refuse()
	items[1].Element.Bindings[1].Target = "payload"
	items[0].Element.Bindings[0].Path = "broken"
	refuse()
	items[0].Element.Bindings[0].Path = "body"
	if !s.Transfer(owner, 1, 1, 0, 1) {
		t.Fatal("presenter not restored")
	}
}
