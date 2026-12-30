//go:build !windows

package update

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTarballPreservesOccupiedPaths(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"1.0.0", "2.0.0", "2.0.0.unpack", "projects"} {
		if err := os.MkdirAll(filepath.Join(root, name, "bin"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name, "bin", "aego"), []byte(name), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("1.0.0", filepath.Join(root, "current")); err != nil {
		t.Fatal(err)
	}
	in := Install{Kind: KindTarball, Root: root}
	file := filepath.Join(t.TempDir(), "build.tar.gz")
	tarball(t, file, "build", "new")
	read := func(name, want string) {
		t.Helper()
		if b, err := os.ReadFile(filepath.Join(root, name, "bin", "aego")); err != nil || string(b) != want {
			t.Errorf("%s contains %q, want %q (%v)", name, b, want, err)
		}
	}
	for step := 0; step < 2; step++ {
		if _, err := in.Apply(file, "2.0.0"); err != nil {
			t.Fatal(err)
		}
		read("current", "new")
		read("previous", "1.0.0")
		for _, name := range []string{"1.0.0", "2.0.0", "2.0.0.unpack", "projects"} {
			read(name, name)
		}
		if _, err := in.Restore(); err != nil {
			t.Fatal(err)
		}
		read("current", "1.0.0")
		read("previous", "new")
	}
}

func TestInvalidTarballTargetKeepsActiveInstall(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "1.0.0", "bin"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "1.0.0", "bin", "aego"), []byte("original"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("1.0.0", filepath.Join(root, "current")); err != nil {
		t.Fatal(err)
	}
	in := Install{Kind: KindTarball, Root: root}
	file := filepath.Join(t.TempDir(), "current.tar.gz")
	tarball(t, file, "build", "new")
	for _, name := range []string{"current", "previous", ".", "", "a/b"} {
		if _, err := in.Apply(file, name); err == nil {
			t.Errorf("accepted version %q", name)
		}
	}
	prior := filepath.Join(root, "previous")
	if err := os.WriteFile(prior, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := in.Apply(file, "2.0.0"); err == nil {
		t.Fatal("replaced occupied previous link")
	}
	if b, err := os.ReadFile(prior); err != nil || string(b) != "keep" {
		t.Fatal("lost previous file")
	}
	if name, err := os.Readlink(filepath.Join(root, "current")); err != nil || name != "1.0.0" {
		t.Fatal("failed update changed current")
	}
	if _, err := os.Lstat(filepath.Join(root, "2.0.0")); !os.IsNotExist(err) {
		t.Fatal("unpublished update remains")
	}
}
