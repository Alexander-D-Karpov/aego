package update

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func editorZip(t *testing.T, extra string, mode os.FileMode, value string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "app.zip")
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	add := func(name string, perm os.FileMode, contents string) {
		t.Helper()
		h := &zip.FileHeader{Name: name}
		h.SetMode(perm)
		w, err := z.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte(contents)); err != nil {
			t.Fatal(err)
		}
	}
	add("Aego Editor.app/Contents/MacOS/aego-editor", 0755, "new")
	add(extra, mode, value)
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestMacAppUpdateKeepsOneBundle(t *testing.T) {
	base := filepath.Join(t.TempDir(), "Aego.app")
	exe := filepath.Join(base, "Contents", "MacOS", "aego-editor")
	if err := os.MkdirAll(filepath.Dir(exe), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("old"), 0755); err != nil {
		t.Fatal(err)
	}
	in := Install{Kind: KindApp, Root: base}
	check := func(want string) {
		t.Helper()
		b, err := os.ReadFile(exe)
		if err != nil || string(b) != want {
			t.Fatal(string(b), err)
		}
	}
	archive := editorZip(t, "__MACOSX/Aego Editor.app/._Contents", 0644, "metadata")
	if _, err := in.Apply(archive, "0.16.0"); err != nil {
		t.Fatal(err)
	}
	check("new")
	for _, bad := range []string{"Other.app/README", "__MACOSX/../extra", "Aego Editor.app/Contents/MacOS/aego-editor"} {
		if _, err := in.Apply(editorZip(t, bad, 0644, "extra"), "0.16.0"); err == nil {
			t.Fatalf("unexpectedly accepted %q", bad)
		}
		check("new")
	}
	if _, err := in.Apply(editorZip(t, "Aego Editor.app/Contents/link", os.ModeSymlink|0777, "../../../other"), "0.16.0"); err == nil {
		t.Fatal("accepted external link")
	}
	if _, err := in.Restore(); err != nil {
		t.Fatal(err)
	}
	check("old")
}
