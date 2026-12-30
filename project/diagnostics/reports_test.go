package diagnostics

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.akarpov.ru/aego/core/errs"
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

func TestReportFormats(t *testing.T) {
	const body = "local"
	entry := fmt.Sprintf(`{"File":"log.txt","Bytes":5,"SHA256":"%x"}`, sha256.Sum256([]byte(body)))
	current := `{"Version":1,"Sections":[` + entry + `]}`
	for _, tc := range []struct {
		name, metadata string
		code           errs.Code
	}{
		{"legacy", "", ""}, {"current", current, ""},
		{"unknown", strings.Replace(current, `"Version":1`, `"Version":99`, 1), errs.FormatVersion},
		{"damaged", strings.Replace(current, `"Bytes":5`, `"Bytes":6`, 1), errs.FormatInvalid},
		{"duplicate", strings.Replace(current, entry, entry+","+entry, 1), errs.FormatInvalid},
		{"truncated", current[:len(current)-1], errs.FormatInvalid},
	} {
		root := t.TempDir()
		name := "20060102-150405.000"
		files := map[string]string{"info.aetext": `crash { kind="fault" }`, "log.txt": body}
		if tc.metadata != "" {
			name += "000000-" + strings.Repeat("A", 26)
			files["manifest.json"] = tc.metadata
		}
		dir := filepath.Join(root, ".aego/crash", name)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		for file, data := range files {
			if err := os.WriteFile(filepath.Join(dir, file), []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
		}
		reports := CrashReports(root)
		if len(reports) != 1 {
			t.Fatal(tc.name, reports)
		}
		data, err := reports[0].LocalSection(root, "log.txt")
		if tc.code == "" {
			if err != nil || string(data) != body {
				t.Fatal(tc.name, err)
			}
		} else if data != nil || !errs.Has(err, tc.code) {
			t.Fatalf("%s: %v", tc.name, err)
		}
		t.Logf("format report/%s checked", tc.name)
	}
}
