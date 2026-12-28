package edit

import (
	"bytes"
	"crypto/sha256"
	"os"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/editor/core/state"
	"go.akarpov.ru/aego/script/vm"
)

const crashFile = "scripts/player/player.aes"

func addFault(t *testing.T, root string) {
	name := filepath.Join(root, crashFile)
	source, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	source = bytes.Replace(source, []byte("motionPhase += dt"), []byte("denominator := 0\n\t\tif 10 / denominator > 0 { motionPhase += dt }"), 1)
	if err := os.WriteFile(name, source, 0600); err != nil {
		t.Fatal(err)
	}
}
func checkScriptFault(t *testing.T, s *Session) {
	root := s.Project.Root
	source, err := os.ReadFile(filepath.Join(root, crashFile))
	if err != nil {
		t.Fatal(err)
	}
	pc := s.App.Play()
	reports := state.CrashReports(root)
	if len(reports) != 1 {
		t.Fatal("expected one script report", reports, s.App.ConsoleMessages())
	}
	report := reports[0]
	line := bytes.Count(source[:bytes.Index(source, []byte("10 / denominator"))], []byte{'\n'}) + 1
	if report.Kind != "script" || report.Code != vm.CodeDivZero || report.Path != crashFile || report.Line != line || report.Frames[0].Source != sha256.Sum256(source) || report.Frames[0].Column <= 1 {
		t.Fatalf("wrong frame: %+v", report)
	}
	if pc.Frames() < 2 {
		t.Fatal("an isolated script fault stopped the world")
	}
}
