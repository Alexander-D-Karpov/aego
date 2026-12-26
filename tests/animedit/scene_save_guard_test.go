package animedit_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/editor/core/animedit"
	"go.akarpov.ru/aego/scene/sceneio"
)

func TestSaveAllPreservesAnimationPreview(t *testing.T) {
	r := newRig(t)
	original := r.tint()
	baseline := sceneio.Save(r.s)
	r.svc.SetMode(animedit.Preview)
	r.svc.SetTime(0.5)
	before := r.tint()
	if near(before.R, original.R) && near(before.B, original.B) {
		t.Fatal("preview did not change the rendered tint")
	}
	if err := r.m.SaveAll(); err != nil {
		t.Fatal("Save All rejected the animation preview", err)
	}
	disk, err := os.ReadFile(filepath.Join(r.root, "main.aescene"))
	if err != nil || !bytes.Equal(disk, baseline) {
		t.Fatal("Save All serialized the preview instead of the scene", err)
	}
	if got := r.tint(); got != before {
		t.Fatal("Save All changed the active animation preview", got, before)
	}
	if r.d.Dirty() {
		t.Fatal("Save All left the existing scene dirty")
	}
	r.svc.SetMode(animedit.Normal)
	if got := r.tint(); got != original {
		t.Fatal("leaving Preview did not restore the original tint", got, original)
	}
}
