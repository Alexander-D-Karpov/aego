package summary

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.akarpov.ru/aego/project/diagnostics"
)

func TestShareReportAllowlist(t *testing.T) {
	const secret = "hidden-secret"
	r := diagnostics.CrashReport{Dir: secret, Engine: "0.15.1-" + secret, Where: "/home/" + secret, Kind: secret, Message: `{"url":"https://example.org/?q=hidden-secret"}`, Code: "AES6002:" + secret, Frames: []diagnostics.CrashFrame{{Path: secret, Function: secret, Line: 21, Column: 4}}, Omitted: []string{secret}}
	checkSharedArchive(t, r, secret)
}

func TestPrivateCrashSections(t *testing.T) {
	root := t.TempDir()
	const secret = "private-fixture"
	dir := filepath.Join(root, ".aego", "crash", secret)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		"info.aetext":            `crash { kind="private-fixture" engine="0.15.1" where="/home/private-fixture" message="private-fixture" }`,
		"script.stack":           "scripts/private-fixture.aes:21 private-fixture",
		"events.log":             "plugin demo payload=private-fixture",
		"trace.json":             `{"name":"private-fixture"}`,
		"scene.aescene":          "private-fixture",
		"private-fixture.plugin": "private-fixture",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	reports := diagnostics.CrashReports(root)
	if len(reports) != 1 || reports[0].Message != secret || len(reports[0].Frames) != 1 {
		t.Fatal(reports)
	}
	r := reports[0]
	if len(r.Sections) != 3 {
		t.Fatal(r.Sections)
	}
	for _, key := range r.Sections {
		b, err := r.LocalSection(root, key)
		if err != nil || !bytes.Contains(b, []byte(secret)) {
			t.Fatal(key, err)
		}
	}
	if _, err := r.LocalSection(root, secret+".plugin"); err == nil {
		t.Fatal("unknown file readable")
	}
	checkSharedArchive(t, r, secret)
}

func checkSharedArchive(t *testing.T, r diagnostics.CrashReport, secret string) {
	t.Helper()
	root := t.TempDir()
	preview, err := Preview(r)
	if err != nil {
		t.Fatal(err)
	}
	if files, _ := os.ReadDir(root); len(files) > 0 {
		t.Fatal("preview wrote files")
	}
	r.Frames[0].Line = 55
	name, err := preview.Save(root)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.OpenReader(name)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	if strings.Contains(filepath.Base(name), secret) || len(archive.File) != 1 || archive.File[0].Name != "summary.json" || archive.Comment != "" || archive.File[0].Comment != "" || bytes.Contains(archive.File[0].Extra, []byte(secret)) || bytes.Contains(preview.archive, []byte(secret)) {
		t.Fatal(name)
	}
	f, err := archive.File[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	var doc shareSummary
	if err != nil || bytes.Contains(data, []byte(secret)) || string(data) != preview.Text() || json.Unmarshal(data, &doc) != nil || doc.Replay || doc.Engine != "0.15.1" || doc.Kind != "unknown" || doc.Code != "" || len(doc.Frames) != 1 || doc.Frames[0].Line != 21 {
		t.Fatal(string(data), err)
	}
}
