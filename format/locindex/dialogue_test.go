package locindex

import (
	"testing"

	"go.akarpov.ru/aego/format/locales"
)

func TestDialogueReferences(t *testing.T) {
	table := &locales.Table{Version: 1, Default: "en", Languages: []locales.Language{{Tag: "en"}}}
	for _, key := range []string{"mira", "welcome", "yes"} {
		if err := table.Add("radio", key, "", "Hi"); err != nil {
			t.Fatal(err)
		}
	}
	p, err := locales.Prepare(table)
	if err != nil {
		t.Fatal(err)
	}
	i := New(p)
	const path = "welcome.aedialogue"
	const d = `dialogue version=1 {
 speakers=[{id="operator" name="radio.mira"}]
 entry id="first" {name="call" next={id="start" to="greet"}}
 line id="greet" {speaker="operator" text="radio.welcome" next={id="ask" to="answers"}}
 choice id="answers" {
 fallback={id="stop" to="end"}
 option id="ok" {text="radio.yes" enabled={visited="first"} reason="radio.locked" next={id="accept" to="end"}}
 }
 end id="end" {result="done"}
 }`
	if err := i.Dialogue(path, []byte(d)); err != nil {
		t.Fatal(err)
	}
	if err := i.Dialogue(path, []byte(d[:len(d)-2])); err == nil {
		t.Fatal("partial catalog scan")
	}
	for j, want := range []string{"operator", "greet", "ok"} {
		uses := i.ByID[table.Entries[j].ID]
		if len(uses) != 1 || uses[0].Element != want || uses[0].Path != path {
			t.Fatal(want, uses)
		}
	}
	if len(i.Missing) != 1 || i.Missing[0].Element != "ok" || i.Missing[0].Field != "reason" {
		t.Fatal(i.Missing)
	}
}
