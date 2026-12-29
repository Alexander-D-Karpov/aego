package icon

import (
	"image"
	"os"
	"path/filepath"
	"testing"
)

func TestReadProjectIcon(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "game")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	img, err := PNG(image.NewNRGBA(image.Rect(0, 0, 16, 16)))
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{parent, root} {
		if err := os.WriteFile(filepath.Join(dir, "icon.png"), img, 0600); err != nil {
			t.Fatal(err)
		}
	}
	data, err := ReadProjectPNG(root, "icon.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Decode(data, "icon.png"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"../icon.png", filepath.Join(parent, "icon.png"), "."} {
		if _, err := ReadProjectPNG(root, path); err == nil {
			t.Errorf("read %q", path)
		}
	}
	if err := os.Symlink(filepath.Join(parent, "icon.png"), filepath.Join(root, "outside.png")); err == nil {
		if _, err := ReadProjectPNG(root, "outside.png"); err == nil {
			t.Fatal("followed symlink outside project")
		}
	}
}
