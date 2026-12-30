//go:build aego_export_smoke && !js

package upgrade

import (
	"archive/zip"
	"bytes"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/assembly/builtin"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/project"
)

type historicProject struct{ version, commit, example string }

// There was no 0.14 tag. Use the last cooperative example before dialogue landed.
var history = []historicProject{
	{"0.13", "90398908cf3abe29de1d3d5c154d7416009091b5", "physics-sandbox"},
	{"0.14", "06c832f55919eec8692b615fe42b443011bde6f6", "ui-coop"},
	{"0.15.1", "d836b002158c2c42e67cb468dbd0761e40d7735d", "last-signal"},
}

func (h historicProject) extract(t *testing.T) string {
	t.Helper()
	return extractTree(t, h.commit+":examples/"+h.example, h.example)
}
func extractTree(t *testing.T, ref, name string) string {
	t.Helper()
	base := t.TempDir()
	file := filepath.Join(base, "example.zip")
	out, err := exec.CommandContext(t.Context(), "git", "-C", "../../..", "archive", "--format=zip", "--output="+file, ref).CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v %s", ref, err, out)
	}
	z, err := zip.OpenReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	root := filepath.Join(base, name)
	if err := os.CopyFS(root, z); err != nil {
		t.Fatal(err)
	}
	return root
}

func sourceText(t *testing.T, root, name string) string {
	t.Helper()
	text, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func review(t *testing.T, src string) *Plan {
	t.Helper()
	p, err := Preview(t.Context(), src)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func assertFiles(t *testing.T, src string, plan *Plan, changed bool) {
	t.Helper()
	if err := verifyInputs(t.Context(), src, plan, changed); err != nil {
		t.Fatal(err)
	}
}

func TestArchivedProjects(t *testing.T) {
	for _, h := range history {
		t.Run(h.version, func(t *testing.T) {
			src := h.extract(t)
			before := sourceText(t, src, project.FileName)
			want := h.version == "0.13"
			if need, err := NeedsReview(src); err != nil || need != want {
				t.Fatal(need, err)
			}
			pl := review(t, src)
			if (pl.Before != pl.After) != want || pl.ID != review(t, src).ID || sourceText(t, src, project.FileName) != before {
				t.Fatal("unstable plan")
			}
			assertFiles(t, src, pl, false)
			if _, err := os.Stat(filepath.Join(src, ".aego")); !errors.Is(err, fs.ErrNotExist) {
				t.Fatal("files created on open", err)
			}
			t.Logf("upgrade %s/open checked", h.version)
			archiveCopies(t, h, src, pl)
			if !want {
				// Exercise writes separately from the no-op check on the unmodified archive.
				useLegacyInput(t, src)
			}
			archiveChanges(t, h, src)
		})
	}
	src := history[2].extract(t)
	raw := strings.Replace(sourceText(t, src, project.FileName), "project version=1", "project version=999", 1)
	file(t, filepath.Join(src, project.FileName), raw)
	if _, err := NeedsReview(src); err == nil || !strings.Contains(err.Error(), "newer engine") {
		t.Fatal(err)
	}
	if _, err := Preview(t.Context(), src); err == nil || !strings.Contains(err.Error(), "newer engine") || raw != sourceText(t, src, project.FileName) {
		t.Fatal("unknown version", err)
	}
	t.Log("upgrade future/unknown-version checked")
}

func archiveCopies(t *testing.T, h historicProject, src string, pl *Plan) {
	t.Helper()
	ctx := t.Context()
	before := sourceText(t, src, project.FileName)
	trial := filepath.Join(t.TempDir(), "trial")
	if err := Copy(ctx, src, trial, pl.ID); err != nil {
		t.Fatal(err)
	}
	assertFiles(t, src, pl, false)
	assertFiles(t, trial, pl, true)
	if next := review(t, trial); next.Before != pl.After || next.Before != next.After || len(next.Steps) != 0 {
		t.Fatal("trial needs another conversion")
	}
	t.Logf("upgrade %s/copy checked", h.version)
	snapshot := filepath.Join(t.TempDir(), "original")
	if err := Backup(ctx, src, snapshot, pl.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(ctx, src, snapshot, pl.ID, false); err != nil {
		t.Fatal(err)
	}
	assertFiles(t, src, pl, true)
	if sourceText(t, src, project.FileName) != sourceText(t, trial, project.FileName) {
		t.Fatal("trial differs from in-place result")
	}
	t.Logf("upgrade %s/original checked", h.version)
	if _, err := Apply(ctx, src, snapshot, pl.ID, false); err != nil {
		t.Fatal(err)
	}
	if next := review(t, src); next.Before != next.After || len(next.Steps) != 0 {
		t.Fatal("repeated conversion")
	}
	t.Logf("upgrade %s/again checked", h.version)
	if _, err := Apply(ctx, src, snapshot, pl.ID, true); err != nil {
		t.Fatal(err)
	}
	assertFiles(t, src, pl, false)
	if sourceText(t, src, project.FileName) != before {
		t.Fatal("rollback changed settings")
	}
	t.Logf("upgrade %s/rollback checked", h.version)
}

func useLegacyInput(t *testing.T, src string) {
	t.Helper()
	raw := sourceText(t, src, project.FileName)
	n, spans, err := aetext.ParseSource([]byte(raw), project.FileName, aetext.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	input := n.Block("input", "")
	if input == nil {
		t.Fatal("no input section")
	}
	span := spans[input.Pos]
	const legacy = "input { axes { horizontal { negative=A positive=D altNegative=Left altPositive=Right } } }"
	file(t, filepath.Join(src, project.FileName), raw[:span.Start]+legacy+raw[span.End:])
}

func insertSection(t *testing.T, raw, section string) string {
	t.Helper()
	header, body, ok := strings.Cut(raw, "\n")
	if !ok || !strings.HasSuffix(strings.TrimSpace(header), "{") {
		t.Fatal("unexpected archived project header")
	}
	return header + "\n" + section + body
}

func TestInsertArchivedSection(t *testing.T) {
	for _, newline := range []string{"\n", "\r\n"} {
		header := "project version=1 {" + newline
		body := "  name=demo" + newline + "}" + newline
		if got := insertSection(t, header+body, oldWeather); got != header+oldWeather+body {
			t.Fatalf("changed archived text for %q: %q", newline, got)
		}
	}
}

func archiveChanges(t *testing.T, h historicProject, src string) {
	t.Helper()
	ctx := t.Context()
	doc := filepath.Join(src, project.FileName)
	raw := sourceText(t, src, project.FileName)
	const extra = "  tool.private { title=\"Маяк\" } // retained by the author\r\n"
	file(t, doc, insertSection(t, raw, extra))
	marker := "tests/данные/кадр.txt"
	file(t, filepath.Join(src, marker), "untracked")
	pl := review(t, src)
	if len(pl.Steps) != 1 || pl.Steps[0].From != 1 || pl.Steps[0].To != 2 || pl.Before == pl.After {
		t.Fatalf("missing conversion: %+v", pl.Steps)
	}
	if !bytes.Contains(pl.result, []byte(extra)) {
		t.Fatal("unknown section or comment changed")
	}
	if _, err := preview(ctx, src, builtin.Default().Without("input")); err == nil || !strings.Contains(err.Error(), "input") {
		t.Fatal("unresolved required input module", err)
	}
	assertFiles(t, src, pl, false)
	t.Logf("upgrade %s/missing-owner checked", h.version)
	checkSpaceBeforeBackup(t, src, pl)
	t.Logf("upgrade %s/full-disk checked", h.version)
	dest := filepath.Join(t.TempDir(), "backup")
	if err := Backup(ctx, src, dest, pl.ID); err != nil {
		t.Fatal(err)
	}
	backupRoot := filepath.Join(dest, "original")
	if sourceText(t, backupRoot, marker) != "untracked" || sourceText(t, backupRoot, project.FileName) != sourceText(t, src, project.FileName) {
		t.Fatal("missing input")
	}
	for _, action := range []string{"edited", "untracked", "unicode"} {
		t.Logf("upgrade %s/%s checked", h.version, action)
	}
	file(t, filepath.Join(src, marker), "live edits")
	if _, err := Apply(ctx, src, dest, pl.ID, false); err == nil || !strings.Contains(err.Error(), marker) {
		t.Fatal("changed input", err)
	}
	if sourceText(t, src, marker) != "live edits" {
		t.Fatal("lost live edits")
	}
	t.Logf("upgrade %s/changed checked", h.version)
	file(t, filepath.Join(src, marker), "untracked")
	p, err := project.Load(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := pipeline.WithProjectWrite(p, func() error {
		_, err := Apply(ctx, src, dest, pl.ID, false)
		if err == nil || !strings.Contains(err.Error(), "project busy") {
			t.Errorf("concurrent writer: %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	assertFiles(t, src, pl, false)
	t.Logf("upgrade %s/concurrent checked", h.version)
	if s, err := Apply(ctx, src, dest, pl.ID, false); err != nil || s.State != "upgraded" {
		t.Fatal(s, err)
	}
	assertFiles(t, src, pl, true)
	file(t, filepath.Join(src, marker), "live edits")
	slot := "tests/player.aesave"
	file(t, filepath.Join(src, slot), "new slot")
	if _, err := Apply(ctx, src, dest, pl.ID, true); err == nil || !strings.Contains(err.Error(), marker) {
		t.Fatal("rollback conflict", err)
	}
	copy := filepath.Join(t.TempDir(), "recovered")
	if err := RestoreCopy(ctx, dest, copy, pl.ID); err != nil {
		t.Fatal(err)
	}
	assertFiles(t, copy, pl, false)
	if sourceText(t, src, slot) != "new slot" || sourceText(t, src, marker) != "live edits" {
		t.Fatal("lost new save or edits")
	}
	if _, err := os.Stat(filepath.Join(copy, slot)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("save in source backup", err)
	}
	file(t, filepath.Join(src, marker), "untracked")
	t.Logf("upgrade %s/conflict checked", h.version)
	if s, err := Apply(ctx, src, dest, pl.ID, true); err != nil || s.State != "original" {
		t.Fatal(s, err)
	}
	assertFiles(t, src, pl, false)
	if sourceText(t, src, slot) != "new slot" {
		t.Fatal("lost save on rollback")
	}
	t.Logf("upgrade %s/new-save checked", h.version)
	file(t, filepath.Join(backupRoot, marker), "Untracked")
	if _, err := Verify(ctx, dest, pl.ID); err == nil {
		t.Fatal("damaged backup")
	}
	if _, err := Apply(ctx, src, dest, pl.ID, false); err == nil {
		t.Fatal("damaged backup applied")
	}
	assertFiles(t, src, pl, false)
	t.Logf("upgrade %s/damaged checked", h.version)
	trial := filepath.Join(t.TempDir(), "copy")
	if err := Copy(ctx, src, trial, pl.ID); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sourceText(t, trial, project.FileName), extra) {
		t.Fatal("lost unknown section or comment")
	}
	for _, action := range []string{"unknown", "comment"} {
		t.Logf("upgrade %s/%s checked", h.version, action)
	}
}

func TestArchivedRecovery(t *testing.T) {
	for _, h := range history {
		t.Run(h.version, func(t *testing.T) {
			src := h.extract(t)
			if h.version != "0.13" {
				useLegacyInput(t, src)
			}
			plan := review(t, src)
			backup := src + ".backup-" + plan.ID[:10]
			if err := Backup(t.Context(), src, backup, plan.ID); err != nil {
				t.Fatal(err)
			}
			interruptAtCheckpoints(t, src, backup, plan, h.version)
		})
	}
}

func TestArchivedPreview(t *testing.T) {
	for _, h := range history {
		t.Run(h.version, func(t *testing.T) {
			src := h.extract(t)
			raw := sourceText(t, src, project.FileName)
			file(t, filepath.Join(src, project.FileName), insertSection(t, raw, oldWeather))
			checkDiff(t, src)
			if _, err := os.Stat(filepath.Join(src, ".aego")); !errors.Is(err, fs.ErrNotExist) {
				t.Fatal("preview wrote to source", err)
			}
			for _, action := range []string{"move", "type", "delete", "add"} {
				t.Logf("upgrade %s/%s checked", h.version, action)
			}
		})
	}
}
