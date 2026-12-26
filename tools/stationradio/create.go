// Package stationradio adds an optional radio exercise to a fresh Signal Station project.
package stationradio

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"go.akarpov.ru/aego/app/projects"
	"go.akarpov.ru/aego/format/locales"
	"go.akarpov.ru/aego/modules/input"
)

//go:embed radio.aes.inc
var radio string

//go:embed watch.aedialogue
var graph []byte

//go:embed link.aesequence
var link []byte

const linkID = "15e30000000000000000000000000002"

const graphID = "15e30000000000000000000000000001"

func Create(engine, dst string) error {
	p, err := projects.Create(projects.Options{Dir: dst, Engine: engine, Module: "station", Example: "ui-coop"})
	if err != nil {
		return err
	}
	in := p.Block("input")
	if in == nil {
		return fmt.Errorf("missing input map for Signal Station")
	}
	var cfg input.Config
	if err = input.Decode(in, &cfg); err != nil {
		return err
	}
	for _, a := range [][3]string{{"Personal", "Key.Q", "Pad.LB"}, {"AllHands", "Key.E", "Pad.RB"}} {
		action := input.Action{Name: a[0], Kind: input.Button}
		for _, k := range a[1:] {
			b, err := input.ParseBinding(k)
			if err != nil {
				return err
			}
			action.Bindings = append(action.Bindings, b)
		}
		cfg.Actions = append(cfg.Actions, action)
		for i := range cfg.Contexts {
			if cfg.Contexts[i].Name == "Gameplay" {
				cfg.Contexts[i].Actions = append(cfg.Contexts[i].Actions, a[0])
			}
		}
	}
	if err = cfg.Validate(); err != nil {
		return err
	}
	in.Fields, in.Blocks = nil, nil
	input.Encode(&cfg, in)
	if err = p.Save(); err != nil {
		return err
	}
	write := func(name string, b []byte) error { return os.WriteFile(filepath.Join(p.Root, name), b, 0644) }
	if err = write("assets/watch.aedialogue", graph); err != nil {
		return err
	}
	if err = write("assets/watch.aedialogue.meta", []byte(`meta version=1 {
  id="`+graphID+`"
  importer="dialogue"
  importerVersion=1
  settings {}
}
`)); err != nil {
		return err
	}
	if err = write("assets/link.aesequence", link); err != nil {
		return err
	}
	if err = write("assets/link.aesequence.meta", []byte(`meta version=1 {
  id="`+linkID+`"
  importer="sequence"
  importerVersion=1
  settings {}
}
`)); err != nil {
		return err
	}
	catalog := "assets/station.aeloc"
	src, err := os.ReadFile(filepath.Join(p.Root, catalog))
	if err != nil {
		return err
	}
	table, err := locales.Parse(src)
	if err != nil {
		return err
	}
	for i, row := range [][4]string{
		{"private", "Personal call", "Личный вызов", "مكالمة خاصة"},
		{"crew", "Crew channel", "Общий канал", "قناة الطاقم"},
		{"coordinates", "P1 left, P2 right", "P1 влево, P2 вправо", "الأول يسارا والثاني يمينا"},
		{"send", "Transmit", "Передать", "إرسال"},
		{"hold", "Wait", "Ждать", "انتظار"},
		{"held", "Holding the signal", "Передача отложена", "تم تأجيل الإرسال"},
		{"sent", "Signal sent", "Сигнал отправлен", "تم الإرسال"},
	} {
		e := locales.Entry{ID: fmt.Sprintf("15e3000000000000000000000000001%d", i), Domain: "station", Name: row[0], Translations: make(map[string]locales.Translation)}
		for j, lang := range []string{"en", "ru", "ar"} {
			e.Translations[lang] = locales.Translation{State: "ready", Source: 1, Revision: 1, Forms: map[string]string{"other": row[j+1]}}
		}
		table.Entries = append(table.Entries, e)
	}
	body, err := table.Write()
	if err != nil {
		return err
	}
	if err = write(catalog, body); err != nil {
		return err
	}
	for _, patch := range []struct {
		path  string
		edits [][2]string
	}{
		{"scenes/main.aescene", [][2]string{{"StationVoice=", `Watch=asset("` + graphID + `") Sweep=asset("` + linkID + `") StationVoice=`}}},
		{"scripts/demo/console.aes", [][2]string{
			{`"aego/audio"`, `"aego/audio"
    "aego/dialogue"
    "aego/sequence"`},
			{"script Console {", "script Console {\n" + radio},
			{"        updatePilot(One, 0, dt)", "        radioStep()\n        updatePilot(One, 0, dt)"},
			{"        p := actor.Position()", "        if radioBusy(seat) { return }\n        p := actor.Position()"},
			{`if input.PressedP(0, "Beacon")`, `if !radioBusy(0) && input.PressedP(0, "Beacon")`},
			{"        board := ui.Open(Deck)", "        radioDisplay(dt)\n        board := ui.Open(Deck)"},
		}},
		{"assets/relay.aeui", label("02", "30", "Join", "anchors=[0.5,1,0.5,1] pivot=[0.5,1] rect=[0,-87,436,30]")},
		{"assets/pilot.aeui", label("11", "31", "Pilot", "rect=[12,54,245,26]")},
	} {
		src, err := os.ReadFile(filepath.Join(p.Root, patch.path))
		if err != nil {
			return err
		}
		text := string(src)
		for _, pair := range patch.edits {
			if strings.Count(text, pair[0]) != 1 {
				return fmt.Errorf("unexpected Signal Station template in %s near %q", patch.path, pair[0])
			}
			text = strings.Replace(text, pair[0], pair[1], 1)
		}
		if err = write(patch.path, []byte(text)); err != nil {
			return err
		}
	}
	return nil
}

func label(first, id, next, rect string) [][2]string {
	const prefix = `node("149000000000000000000000000000`
	child := prefix + id + `")`
	tag := `  label "` + next + `"`
	return [][2]string{
		{"children=[" + prefix + first, `children=[` + child + "," + prefix + first},
		{tag, `  label "Radio" version=1 id=` + child + ` {
    ` + rect + ` ink=#ffe384ff bindings=[{source=param path="radio" target=text optional=true fallback=""}]
  }
` + tag},
	}
}
