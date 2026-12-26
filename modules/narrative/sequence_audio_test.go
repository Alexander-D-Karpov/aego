package narrative

import (
	"testing"

	"go.akarpov.ru/aego/contracts/cinematic"
	"go.akarpov.ru/aego/contracts/localization"
	"go.akarpov.ru/aego/core/ids"
	media "go.akarpov.ru/aego/core/mediatime"
)

type cueLog struct {
	live     map[uint64]cinematic.SoundCue
	calls    uint64
	at       float64
	language uint64
}

func (a *cueLog) Media(id ids.AssetID) ids.AssetID { id.Lo += a.language; return id }
func (a *cueLog) StartCue(c cinematic.SoundCue) uint64 {
	a.calls++
	a.live[a.calls] = c
	return a.calls
}
func (a *cueLog) SyncCue(id uint64, gain, speed float32) (float64, bool) {
	c, ok := a.live[id]
	if ok {
		c.Gain = gain
		c.Speed = speed
		a.live[id] = c
	}
	return a.at, ok
}
func (a *cueLog) StopCue(id uint64) { delete(a.live, id) }

func TestSequenceAudioRestoreAndStop(t *testing.T) {
	s, h, _ := fixtureFromSource(t, `sequence version=1 {
 duration=211680000 fps=60
 role id="bank" {kind="bus"}
 track id="cue" {kind="sound" role="bank" property="fx"
 clip id="a" {asset=asset("00000000000000000000000000000001") start=0 end=70560000 in=35280000 speed=2 fadeIn=35280000 pan=-0.75 bus="radio" key {at=0 value=0.5}}
 clip id="b" {asset=asset("00000000000000000000000000000001") start=70560000 end=141120000 spatial=true}
 }
 }`)
	log := &cueLog{live: map[uint64]cinematic.SoundCue{}, language: 1}
	s.world.SetView(cinematic.TrackMixerID, log)
	s.world.SetView(localization.ServiceID, log)
	run, err := s.PlaySequence(h, ids.NewAssetID(), "cue", "one", []Binding{{"bank", h}})
	if err != nil {
		t.Fatal(err)
	}
	show := func(n int) {
		t.Helper()
		before := movieDigest(s)
		s.drawSequences()
		if len(log.live) != n || movieDigest(s) != before {
			t.Fatal(n, log.live)
		}
	}
	step := func(verb string) {
		if !s.ControlSequence(h, run, 0, verb, "") {
			t.Fatal(verb)
		}
	}
	s.stepSequences(.25)
	show(1)
	c := log.live[1]
	if c.Source != media.Second || c.Target != h || c.Speed != 2 || c.Gain != .25 || c.Pan != -.75 || c.Bus != "radio" || c.Asset.Lo != 2 {
		t.Fatal(c)
	}
	snap := saveMovie(t, s)
	log.language = 2
	log.at = 1.5
	s.stepSequences(.25)
	show(1)
	if log.calls != 1 || log.live[1].Gain != .5 || log.live[1].Asset != c.Asset {
		t.Fatal(log)
	}
	log.at = .1
	show(1)
	if log.calls != 2 || log.live[2].Asset != c.Asset || log.live[2].Source != media.Second*3/2 {
		t.Fatal("resync changed the selected take", log)
	}
	step("pause")
	show(0)
	step("resume")
	show(1)
	if log.live[3].Source != media.Second*3/2 {
		t.Fatal(log)
	}
	s.stepSequences(.5)
	show(1)
	if b := log.live[4]; b.Asset.Lo != 3 || !b.Spatial || b.Source != 0 {
		t.Fatal(b)
	}
	if err := loadMovie(s, snap); err != nil {
		t.Fatal(err)
	}
	if len(log.live) != 0 {
		t.Fatal("restore left a voice", log)
	}
	s.world.SetReplaying(true)
	show(0)
	s.world.SetReplaying(false)
	show(1)
	if log.live[5].Source != c.Source {
		t.Fatal(log)
	}
	s.world.Time.SetBarrier(true)
	show(0)
	s.world.Time.SetBarrier(false)
	s.world.Time.SetPaused(true)
	show(0)
	s.world.Time.SetPaused(false)
	show(1)
	step("skip")
	show(0)
	s.stepSequences(1.0 / 60)
	show(0)
}
