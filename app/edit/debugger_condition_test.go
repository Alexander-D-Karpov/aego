package edit

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/script/debugger"
)

func TestCodeConditions(t *testing.T) {
	before := i18n.Default().Language()
	t.Cleanup(func() { i18n.Default().SetLanguage(before) })
	for _, lang := range []string{i18n.English, i18n.Russian} {
		for _, mode := range []string{"driver", "input"} {
			for _, tc := range []string{"true", "false", "nth", "log", "invalid"} {
				t.Run(lang+"/"+mode+"/"+tc, func(t *testing.T) { checkCondition(t, lang, mode, tc) })
			}
		}
	}
}

func checkCondition(t *testing.T, lang, mode, tc string) {
	t.Setenv("AEGO_LANG", lang)
	p := platformerAuthoringProject(t)
	const file = "scripts/player/player.aes"
	path := filepath.Join(p.Root, file)
	base, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	const marker = "motionPhase += dt"
	offset := bytes.Index(base, []byte(marker))
	if offset < 0 {
		t.Fatal("missing Update")
	}
	at := func(shift int) debugger.Position {
		return debugger.Position{File: file, Line: bytes.Count(base[:offset], []byte("\n")) + 1 + shift}
	}
	src := bytes.Replace(base, []byte(marker), []byte("sum := 0\n\t\tfor n := 0; n < 6; n++ {\n\t\t\tsum += n\n\t\t}\n\t\t"+marker), 1)
	if err := os.WriteFile(path, src, 0644); err != nil {
		t.Fatal(err)
	}
	s, err := Open(p, headless(), platformerAuthoringModule{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Step()
	ctx := s.App.Context()
	doc, err := ctx.Docs.Open("scenes/main.aescene")
	if err != nil {
		t.Fatal(err)
	}
	s.Step()
	pc, d := s.App.Play(), s.Scripts.Debugger()
	d.Toggle(at(0))
	d.Toggle(at(4))
	if err := pc.Start(doc); err != nil {
		t.Fatal(err)
	}
	for range 12 {
		pc.Tick(1.0 / 60)
		if d.Waiting() {
			break
		}
	}
	if !d.Waiting() || d.Stopped().Stack[0].Line != at(0).Line {
		t.Fatal(d.Points, s.App.ConsoleMessages())
	}
	s.Step()
	s.Step()
	seed := pc.World().Random.State()
	point := debugger.Breakpoint{Position: at(2)}
	var expected, logs []string
	switch tc {
	case "true":
		point.Condition = "n == 2"
		expected = []string{"2"}
	case "false":
		point.Condition = "n < 0"
	case "nth":
		point.Every = 3
		expected = []string{"2", "5"}
	case "log":
		point.Log = "visit {n}"
		logs = []string{"visit 0", "visit 1", "visit 2", "visit 3", "visit 4", "visit 5"}
	case "invalid":
		point.Condition = "rand.Int(7) == 0"
		expected = []string{"0", "1", "2", "3", "4", "5"}
	}
	if mode == "input" {
		in := codeTestInput(s)
		in.key(input.KeyDown, 0)
		in.key(input.KeyDown, 0)
		in.key(input.KeyEnd, 0)
		in.key(input.KeyF9, 0)
		cmd, ok := ctx.Commands.Get("code.edit_breakpoint")
		label := "Edit Breakpoint"
		if lang == i18n.Russian {
			label = "Изменить точку останова"
		}
		if !ok || cmd.Title() != label || cmd.Icon == "" || !ctx.Commands.Enabled(cmd.ID) {
			t.Fatal("edit command", cmd, d.Points)
		}
		in.key(input.KeyF9, input.PrimaryMod())
		if !ctx.UI.AnyPopup() {
			t.Fatal("missing keyboard popup")
		}
		switch tc {
		case "log":
			in.key(input.KeyTab, 0)
			in.text(point.Log)
		case "nth":
			in.key(input.KeyTab, input.ModShift)
			in.text("3")
		default:
			in.text(point.Condition)
		}
		in.key(input.KeyEnter, 0)
		if ctx.UI.AnyPopup() || ctx.Docs.Script(file).Code.Dirty() {
			t.Fatal("focus, dirty or popup after Enter")
		}
	} else if _, err := d.Put(point); err != nil {
		t.Fatal(err)
	}
	if len(d.Points) != 3 {
		t.Fatal(d.Points)
	}
	b := d.Points[2]
	if b.Condition != point.Condition || b.Every != point.Every || b.Log != point.Log || b.Line != point.Line || !b.Bound {
		t.Fatal("wrong configuration", b)
	}
	var stops []string
	for range 8 {
		st := d.Stopped()
		if err := d.Resume(st.ID, debugger.Continue, 0, debugger.Position{}); err != nil {
			t.Fatal(err)
		}
		pc.Tick(1.0 / 60)
		st = d.Stopped()
		if st == nil {
			t.Fatal("missed end")
		}
		if st.Stack[0].Line == at(4).Line {
			break
		}
		if st.Stack[0].Line != at(2).Line || tc == "invalid" && (st.Reason != "condition" || st.Detail == "") || tc != "invalid" && st.Reason != "breakpoint" {
			t.Fatal("unexpected stop", st)
		}
		n, err := d.Watch(st.ID, 0, "n")
		if err != nil {
			t.Fatal(err)
		}
		stops = append(stops, n)
	}
	got, err := d.Watch(d.Stopped().ID, 0, "sum")
	if err != nil || got != "15" || pc.World().Random.State() != seed || !slices.Equal(stops, expected) || !slices.Equal(d.Log, logs) || d.Points[2].Hits != 6 || d.Points[1].Hits != 1 {
		t.Fatal("wrong stops, state or RNG", stops, d.Log, d.Points[2].Hits, got, err)
	}
	t.Log(lang, mode, tc, "stops", stops, "logs", d.Log, "sum", got, "RNG unchanged")
	pc.Stop()
}
