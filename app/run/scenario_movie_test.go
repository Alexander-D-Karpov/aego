package run

import (
	"image"
	"os"
	"path/filepath"
	"testing"
)

func TestMovieSelection(t *testing.T) {
	for _, value := range []string{"1..1", "1..3600+audio", "2..3601", "after:grant:2", "failure:60+audio"} {
		var opt movieOption
		if err := opt.Set(value); err != nil || opt.Set(value) == nil {
			t.Fatal(value, err)
		}
	}
	for _, value := range []string{"", "0..2", "2..1", "4..0", "1..3601", "1..1+sound", "1..4294967297", "after:no", "after:..:4", "failure:61", "failure:0"} {
		var opt movieOption
		if opt.Set(value) == nil {
			t.Fatal(value)
		}
	}
}
func TestMoviePublish(t *testing.T) {
	root := t.TempDir()
	var c runClip
	defer c.abort()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	if err := c.frame(root, img, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, c.report.Path)); !os.IsNotExist(err) {
		t.Fatal("exposed incomplete movie", err)
	}
	if err := c.file.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := c.finish(); err == nil {
		t.Fatal("accepted failed close")
	}
	c.abort()
	if names, err := os.ReadDir(filepath.Join(root, runsDir)); err != nil || len(names) > 0 {
		t.Fatal(names, err)
	}
	if n, err := (&clipWriter{left: 8}).Write(make([]byte, 9)); err == nil || n != 0 {
		t.Fatal(n, err)
	}
}
