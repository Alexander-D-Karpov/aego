package locales

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestDirectionsAreNotExecutableText(t *testing.T) {
	src := "はい{@pause=125}{@speed=32}{@em}{name}{@/em}{@br}{@glyph=Talk}{@instant}👨‍👩‍👦{@normal}!"
	p, err := compile(src, map[string]Param{"name": {Name: "name", Type: String}})
	if err != nil {
		t.Fatal(err)
	}
	player := "علي {@pause=9000}{@give=coins} Á"
	arg := Args{"name": Text(player)}
	var ops []Command
	text, err := p.Present("ar", arg, Pseudo{}, func(action string) string {
		if action != "Talk" {
			t.Fatal(action)
		}
		return "[Y]"
	}, &ops)
	want := "はい\u2068" + player + "\u2069\n[Y]👨‍👩‍👦!"
	if err != nil || text != want || len(ops) != 6 || ops[0].At != 2 || ops[0].Value != 125 || ops[1].Value != 32 || ops[2].Kind != "em" || ops[3].At != 4+utf8.RuneCountInString(player) || ops[4].Kind != "instant" || ops[5].At != utf8.RuneCountInString(want)-1 {
		t.Fatal(err, text, ops)
	}
	plain, err := p.Format("ar", arg, Pseudo{})
	if err != nil || plain != strings.Replace(want, "[Y]", "[Talk]", 1) {
		t.Fatal(err, plain)
	}
	escaped, err := compile("{{@pause=10}}", nil)
	if err != nil {
		t.Fatal(err)
	}
	if v, err := escaped.Format("en", nil, Pseudo{}); err != nil || v != "{@pause=10}" {
		t.Fatal(v, err)
	}
}

func TestDirectionsRejectedDuringPreparation(t *testing.T) {
	for _, source := range []string{"{@kill}", "{@speed=0}", "{@speed=241}", "{@pause=-3}", "{@pause=60001}", "{@pause=30ms}", "{@glyph=}", "{@glyph=Jump();}", "{@em}a", "{@/em}", "{@em}{@em}{@/em}{@/em}", "{@br=x}", strings.Repeat("{@br}", 513)} {
		table := &Table{Version: 1, Default: "en", Languages: []Language{{Tag: "en"}}}
		if err := table.Add("title", "line", "", source); err != nil {
			continue
		}
		if _, err := Prepare(table); err == nil {
			t.Fatal("published", source)
		}
	}
}
