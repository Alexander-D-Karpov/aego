//go:build !aego_runtime

package audio

import (
	"go.akarpov.ru/aego/modules/dataasset/data"
	"slices"
	"testing"

	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/module"
)

func TestScorePreviewOwnsItsVoicesAndEdits(t *testing.T) {
	s, mx, id := scoreFixture(t)
	s.StopMusic(0)
	mx.Skip(500)
	m, types, r := s.m, s.scene.Types(), s.resolver()
	l, err := s.library()
	if err != nil {
		t.Fatal(err)
	}
	src, err := data.Get[MusicScore](l, id)
	if err != nil {
		t.Fatal(err)
	}
	score := *src
	score.Sections = slices.Clone(src.Sections)
	score.Sections[0].Snapshot = MixConversation
	origin := mx.Transport()
	p, err := m.PreviewScore(types, r, id, &score, "")
	if err != nil {
		t.Fatal(err)
	}
	score.Sections[0].ID = "unsaved"
	mx.Skip(12000)
	if p.Status().Section != "dock" || mx.Active() != 2 || !p.Stem("drums", true) || !p.Stems()[1].Enabled || src.Stems[1].Enabled || mx.BusGain(1) > .46 {
		t.Fatal("dirty document isolation", p.Status(), mx.Active(), mx.BusGain(1))
	}
	if err = p.Section("tower"); err != nil || p.Status().Boundary != origin+96000 {
		t.Fatal(err, p.Status())
	}
	if err = p.Cancel(); err != nil {
		t.Fatal(err)
	}
	mx.Skip(96000)
	m.update(0)
	if p.Status().Section != "dock" || mx.Active() != 2 {
		t.Fatal("cancel", p.Status(), mx.Active())
	}
	if err = p.Section("end"); err != nil {
		t.Fatal(err)
	}
	mx.Skip(2000)
	m.update(0)
	if p.Status().Section != "end" || mx.Active() != 1 || len(m.snapshots.layers) != 0 {
		t.Fatal("transition", p.Status(), mx.Active())
	}
	if err = m.Preview(r, src.Stems[0].Clip.ID, true); err != nil {
		t.Fatal(err)
	}
	p.Stop()
	mx.Skip(200)
	if p.Active() || p.Stem("drums", true) || p.Section("end") == nil || mx.Active() != 1 || !mx.Live(m.preview) {
		t.Fatal("stale handle affected replacement")
	}
	p, err = m.PreviewScore(types, r, id, src, "")
	if err != nil {
		t.Fatal(err)
	}
	mx.Skip(500)
	ctx := &module.AttachContext{World: engine.NewWorld("game"), Scene: s.scene, Play: true}
	if err = m.AttachWorld(ctx); err != nil {
		t.Fatal(err)
	}
	defer m.DetachWorld(ctx)
	mx.Skip(500)
	if p.Active() || mx.Active() != 0 {
		t.Fatal("preview leaked into play")
	}
	if _, err = m.PreviewScore(types, r, id, src, ""); err == nil {
		t.Fatal("preview started during play")
	}
}
