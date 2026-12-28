package edit

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/play"
	"go.akarpov.ru/aego/editor/panels/crashes"
	"go.akarpov.ru/aego/editor/panels/scripteditor"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/project/diagnostics"
	"go.akarpov.ru/aego/project/diagnostics/summary"
	"go.akarpov.ru/aego/ui/theme"
)

func TestCrashReplay(t *testing.T) {
	before := i18n.Default().Language()
	t.Cleanup(func() { i18n.Default().SetLanguage(before) })
	for _, lang := range []string{i18n.English, i18n.Russian} {
		for _, mode := range []string{"input", "driver"} {
			t.Run(lang+"/"+mode, func(t *testing.T) { crashReplay(t, lang, mode) })
		}
	}
}

func crashReplay(t *testing.T, lang, mode string) {
	t.Setenv("AEGO_LANG", lang)
	p := platformerAuthoringProject(t)
	legacy := filepath.Join(p.Root, ".aego", "crash", "20261010-115500.123")
	if err := os.MkdirAll(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"info.aetext": "crash { kind=\"script\" engine=\"0.15.1\" }", "script.stack": "scripts/player/player.aes:7 Ready"} {
		if err := os.WriteFile(filepath.Join(legacy, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Open(p, headless(), platformerAuthoringModule{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Step()
	pc, ws := s.App.Play(), s.App.Workspace()
	const file = "scripts/player/player.aes"
	src, err := os.ReadFile(filepath.Join(p.Root, file))
	if err != nil {
		t.Fatal(err)
	}
	off := bytes.Index(src, []byte("motionPhase += dt"))
	if off < 0 {
		t.Fatal(file)
	}
	line := 1 + bytes.Count(src[:off], []byte("\n"))
	if err := pc.StartProject(); err != nil {
		t.Fatal(err)
	}
	const dt = 1.0 / 60
	pc.SetCapture(true, mathx.Vec2{}, mathx.V2(800, 600))
	for range 35 {
		pc.Tick(dt)
	}
	pc.Pause()
	if err := pc.SavePrivateTape(); err != nil {
		t.Fatal(err)
	}
	digest := pc.SavedRecording()
	want := pc.StateHash()
	pc.Pause()
	for range 3 {
		pc.Tick(dt)
	}
	s.crash("fault", "Update", "test only", nil, fmt.Sprintf("%s:%d Update\t%x\t3\n", file, line, sha256.Sum256(src)))
	if err := pc.Seek(20); err != nil {
		t.Fatal(err)
	}
	pc.Pause()
	for range 18 {
		pc.Tick(dt)
	}
	if pc.SavedRecording() != ([32]byte{}) {
		t.Fatal("checkpoint from discarded branch")
	}
	pc.Stop()
	reports := diagnostics.CrashReports(p.Root)
	if len(reports) != 2 || reports[1].Recording != "" || reports[1].Line != 7 || reports[1].Partial {
		t.Fatal(reports)
	}
	report := reports[0]
	if digest == ([32]byte{}) || report.Recording != fmt.Sprintf("%x", digest) || len(report.Frames) != 1 || report.Line != line {
		t.Fatal(report)
	}
	preview, err := summary.Preview(report)
	if err != nil || bytes.Contains([]byte(preview.Text()), []byte(report.Recording)) {
		t.Fatal("private reference in export", err)
	}
	in := codeTestInput(s)
	ws.Focus(crashes.ID)
	s.Step()
	s.Step()
	th := theme.Editor()
	rect := func() mathx.Rect {
		ws.Focus(crashes.ID)
		s.Step()
		r, ok := ws.Tree.PanelRect(crashes.ID)
		if !ok {
			t.Fatal("reports panel hidden")
		}
		return r
	}
	r := rect()
	row := func(r mathx.Rect, n float32) float32 {
		return r.Y + th.Padding + n*(th.RowHeight+th.Spacing) + th.RowHeight/2
	}
	in.click(r.X+r.W/2, row(r, 3))
	s.Step()
	oldDoc := s.App.Context().Docs.Script(file)
	if oldDoc == nil || oldDoc.Code.Cursor() != oldDoc.Code.Offset(6, 0) {
		t.Fatal("legacy frame unavailable")
	}
	r = rect()
	in.click(r.X+r.W/2, row(r, 2))
	s.Step()
	if _, ok := ws.Tree.PanelRect(scripteditor.PanelID(file)); !ok {
		t.Fatal("no script tab")
	}
	doc := s.App.Context().Docs.Script(file)
	if doc.Code.Cursor() != doc.Code.Offset(line-1, 2) {
		t.Fatal("report did not open the saved source position")
	}
	r = rect()
	in.click(r.X+r.W-th.RowHeight/2, row(r, 2))
	start := func() {
		if mode == "input" {
			in.click(r.X+r.W/2, row(r, 1))
			s.Step()
		} else if err := pc.OpenPrivateTape(report.Recording + ".aeplay"); err != nil {
			t.Fatal(err)
		}
	}
	start()
	for i := 0; i < 50 && !pc.CanSaveTape(); i++ {
		s.Step()
	}
	if !pc.Held() || !pc.CanSaveTape() || pc.StateHash() != want || pc.SavedRecording() != digest {
		t.Fatal("replay did not pause at the saved frame", pc.State(), pc.Timeline(), s.App.ConsoleMessages())
	}
	pc.Stop()
	old := p.Name
	p.Name = "Changed project"
	defer func() { p.Name = old }()
	if mode == "input" {
		r = rect()
		start()
		found := false
		for _, entry := range s.App.ConsoleMessages() {
			if strings.Contains(entry.Text, "Recording unavailable") || strings.Contains(entry.Text, "Запись недоступна") {
				found = true
			}
		}
		if !found {
			t.Fatal("missing mismatch notice", s.App.ConsoleMessages())
		}
	} else if err := pc.OpenPrivateTape(report.Recording + ".aeplay"); err == nil {
		t.Fatal("accepted mismatch")
	}
	if pc.State() != play.Stopped || pc.World() != nil {
		t.Fatal("loaded an incompatible recording")
	}
}
