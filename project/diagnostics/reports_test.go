package diagnostics

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOldAndPartialReports(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"a", "b", "broken", ".pending-hidden"} {
		dir := filepath.Join(root, ".aego/crash", name)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if name == "broken" {
			continue
		}
		for file, text := range map[string]string{
			"info.aetext":  "crash { kind=\"fault\" engine=\"0.15.1\" where=\"test\" }",
			"script.stack": "scripts/my file.aes:23 Update\nscripts/test.aes:5 Start\t" + strings.Repeat("0a", 32) + "\t12\n../escape.aes:1 Unsafe\n/abs.aes:1 Unsafe\nC:\\bad.aes:1 Unsafe",
		} {
			if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	reports := CrashReports(root)
	if len(reports) != 3 || !reports[0].Partial {
		t.Fatal(reports)
	}
	r := reports[1]
	if r.Partial || r.Repetitions != 2 || r.Path != "scripts/my file.aes" || r.Line != 23 || len(r.Frames) != 2 || r.Frames[1].Column != 12 || r.Frames[1].Source[0] != 10 {
		t.Fatal(r)
	}
}
