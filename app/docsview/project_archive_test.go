//go:build aego_editor && !js

package docsview

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"testing"
)

func TestEditedProjectPreservesDependencies(t *testing.T) {
	const entry = "levels/cavern.aescene"
	const edited = "scene with Inspector edits"
	files := map[string]string{entry: "original", entry + ".meta": "stable identity", "scripts/main.aes": "script", "project.aego": "project"}
	var archive bytes.Buffer
	w := zip.NewWriter(&archive)
	for name, value := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(f, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(archive.Bytes()))
	out, err := EditedProject(archive.Bytes(), digest, entry, edited)
	if err != nil {
		t.Fatal(err)
	}
	r, err := zip.NewReader(bytes.NewReader(out), int64(len(out)))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.File) != len(files) {
		t.Fatal("project entry count changed")
	}
	for name, want := range files {
		b, err := r.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(b)
		b.Close()
		if name == entry {
			want = edited
		}
		if err != nil || string(data) != want {
			t.Fatalf("%s: %q, %v", name, data, err)
		}
	}
	for _, bad := range []struct{ digest, entry string }{{"wrong", entry}, {digest, "levels/missing.aescene"}, {digest, "../escape.aescene"}} {
		if result, err := EditedProject(archive.Bytes(), bad.digest, bad.entry, edited); err == nil || result != nil {
			t.Fatal("invalid export accepted", bad)
		}
	}
}

func TestEditableTryArchiveMatchesStandardZIPReader(t *testing.T) {
	const entry = "scenes/main.aescene"
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	for _, file := range []string{"project.aego", "scripts/player.aes", entry} {
		w, err := writer.CreateHeader(&zip.FileHeader{Name: file, Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, file); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(archive.Bytes()))
	for _, edited := range []string{"x", string(bytes.Repeat([]byte("мир"), 1000))} {
		out, err := EditedTryProject(archive.Bytes(), digest, entry, edited)
		if err != nil {
			t.Fatal(err)
		}
		r, err := zip.NewReader(bytes.NewReader(out), int64(len(out)))
		if err != nil {
			t.Fatal(err)
		}
		if len(r.File) != 3 {
			t.Fatalf("got %d entries", len(r.File))
		}
		for _, file := range r.File {
			f, err := file.Open()
			if err != nil {
				t.Fatal(err)
			}
			contents, err := io.ReadAll(f)
			f.Close()
			want := file.Name
			if want == entry {
				want = edited
			}
			if err != nil || string(contents) != want {
				t.Fatalf("%s: integrity or content mismatch: %v", file.Name, err)
			}
		}
	}
	if _, err := EditedTryProject(archive.Bytes(), "", entry, "x"); err == nil {
		t.Fatal("invalid digest accepted")
	}
	if _, err := EditedTryProject(archive.Bytes(), digest, "scenes/else.aescene", "x"); err == nil {
		t.Fatal("wrong entry accepted")
	}
}
