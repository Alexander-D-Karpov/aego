package audio

import (
	_ "embed"
	"fmt"
	"strings"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/audio/core/codec/wav"
	"go.akarpov.ru/aego/modules/audio/core/mix"
	"go.akarpov.ru/aego/modules/savegame/save"
	"go.akarpov.ru/aego/scene"
)

type scoreFixtureSource struct {
	asset.Resolver
	audio map[ids.AssetID][]byte
	score ids.AssetID
	src   []byte
}

func (r *scoreFixtureSource) Audio(id ids.AssetID) ([]byte, bool) { v, ok := r.audio[id]; return v, ok }
func (r *scoreFixtureSource) Data(id ids.AssetID) ([]byte, bool)  { return r.src, id == r.score }
func (r *scoreFixtureSource) Table(ids.AssetID) ([]byte, bool)    { return nil, false }
func scoreFixture(t *testing.T) (*Service, *mix.Mixer, ids.AssetID) {
	t.Helper()
	r := &scoreFixtureSource{audio: map[ids.AssetID][]byte{}, score: ids.NewAssetID()}
	clip := func(n int, v float32) string {
		id := ids.NewAssetID()
		pcm := make([]float32, n)
		for i := range pcm {
			pcm[i] = v
		}
		r.audio[id] = asset.EncodeAudio(&asset.AudioArtifact{Format: asset.AudioWAV, Rate: 48000, Channels: 1, Frames: int64(n), Gain: 1, Data: wav.Encode(pcm, 48000, 1, wav.EncodeOptions{Float: true})})
		return id.String()
	}
	r.src = []byte(fmt.Sprintf(`data version=1 type="audio.MusicScore" {
 entry="dock"
 sections=[{id="dock" milliBPM=120000 beats=4 unit=4 outro=asset("%s")}, {id="tower" milliBPM=137325 beats=6 unit=8 intro=asset("%s")}, {id="end" milliBPM=120000 beats=4 unit=4}]
 stems=[{section="dock" id="base" clip=asset("%s") gain=1.0 enabled=true}, {section="dock" id="drums" clip=asset("%s") gain=1.0}, {section="tower" id="air" clip=asset("%s") gain=1.0 enabled=true}, {section="end" id="chord" clip=asset("%s") gain=1.0 enabled=true}]
 markers=[{section="dock" name="door" frame=128}]
 transitions=[{from="dock" to="tower" boundary="bar" curve="cut" bridge=asset("%s")},{from="dock" to="end" boundary="door" curve="cut"},{from="tower" to="dock" boundary="beat" curve="crossfade" fade=0.02}, {from="end" to="dock" boundary="now" curve="fade" fade=0.02}]
}`, clip(31, .01), clip(33, .02), clip(1000, .05), clip(1000, .1), clip(500, .2), clip(200, .25), clip(17, .03)))
	types := scene.NewTypes(schema.NewRegistry())
	if err := registerScore(module.New(types, nil)); err != nil {
		t.Fatal(err)
	}
	if err := types.Schema().Freeze(); err != nil {
		t.Fatal(err)
	}
	sc := scene.New(types, r, scene.Options{})
	mx, err := mix.New(mix.Config{SampleRate: 48000, Channels: 2, Voices: 24, Buses: BusDescs()})
	if err != nil {
		t.Fatal(err)
	}
	s := NewService(&Module{mixer: mx}, sc, engine.NewWorld("music"))
	s.world.SetService(ServiceID, s)
	t.Cleanup(s.close)
	if err := s.PlayScore(r.score, "", 0); err != nil {
		t.Fatal(err)
	}
	return s, mx, r.score
}

func TestScoreLayersAndPortal(t *testing.T) {
	s, mx, id := scoreFixture(t)
	mx.Skip(12023)
	v := s.score.current.ids
	pos := mx.Position(v[0])
	if len(v) != 2 || pos == 0 || pos != mx.Position(v[1]) || mx.VoiceGain(v[1]) != 0 {
		t.Fatal("initial layers", v, pos)
	}
	if !s.Stem("drums", true, 0) {
		t.Fatal("unmute")
	}
	mx.Skip(2048)
	if mx.Position(v[0]) != mx.Position(v[1]) || mx.VoiceGain(v[1]) != 1 {
		t.Fatal("layer drift")
	}
	d := NewService(s.m, s.scene, engine.NewWorld("destination"))
	defer d.close()
	d.world.SetService(ServiceID, d)
	hold := s.HoldPortalMusic()
	s.close()
	hold(d.world)
	hold(d.world)
	if err := d.PlayScore(id, "dock", 0); err != nil {
		t.Fatal(err)
	}
	mx.Skip(1234)
	if !d.Stem("drums", false, 0) {
		t.Fatal("mute")
	}
	mx.Skip(1)
	if d.music != v[0] || mx.Position(v[0]) != mx.Position(v[1]) || mx.Active() != 2 || mx.VoiceGain(v[1]) != 0 {
		t.Fatal("duplicate or restarted music")
	}
}

func TestScoreArrangesTransitionOnActualSamples(t *testing.T) {
	s, mx, id := scoreFixture(t)
	mx.Skip(60000)
	if err := s.PlayScore(id, "tower", 1); err != nil {
		t.Fatal(err)
	}
	if a := s.MusicStatus(); a.Boundary != 96000 || a.Section != "dock" || a.Next != "tower" {
		t.Fatal(a)
	}
	mx.Skip(35999)
	var buf [104]float32
	mx.Mix(buf[:])
	for i := range 52 {
		target := float32(.05)
		switch {
		case i >= 51:
			target = .2
		case i >= 18:
			target = .02
		case i >= 1:
			target = .03
		}
		ratio := buf[2*i] / buf[0]
		if diff := ratio - target/.05; !(diff >= -.0001 && diff <= .0001) {
			t.Fatalf("frame %d: got ratio %v expected %v", 95999+i, ratio, target/.05)
		}
	}
	if s.MusicStatus().Section != "tower" {
		t.Fatal(s.MusicStatus())
	}
	if err := s.PlayScore(id, "dock", 1); err != nil {
		t.Fatal(err)
	}
	if got := s.MusicStatus().Boundary; got != 96050+20972 {
		t.Fatal("wrong beat", got)
	}
}

func TestScoreCancelReplacementAndOutro(t *testing.T) {
	s, mx, id := scoreFixture(t)
	mx.Skip(1025)
	if err := s.PlayScore(id, "tower", 4); err != nil {
		t.Fatal(err)
	}
	if err := s.PlayScore(id, "end", 2); err != errScoreLocked {
		t.Fatal("priority", err)
	}
	if err := s.PlayScore(id, "end", 5); err != nil {
		t.Fatal(err)
	}
	if a := s.MusicStatus(); a.Boundary != 1128 || a.Next != "end" {
		t.Fatal(a)
	}
	if err := s.CancelSection(5); err != nil {
		t.Fatal(err)
	}
	mx.Skip(98000)
	if mx.Active() != 2 || s.MusicStatus().Section != "dock" {
		t.Fatal("canceled transition ran")
	}
	s.score.score.Transitions[0].Boundary = "outro"
	if err := s.PlayScore(id, "tower", 1); err != nil {
		t.Fatal(err)
	}
	if a := s.MusicStatus(); a.Boundary != 100000 {
		t.Fatal(a)
	}
	mx.Skip(975)
	var buf [164]float32
	mx.Mix(buf[:])
	if !(buf[0] < buf[2*31] && buf[2*31] > buf[2*48] && buf[2*48] < buf[2*81]) {
		t.Fatal("outro / bridge / intro / loop", buf)
	}
	s.StopMusic(0)
	mx.Skip(1000)
	if mx.Active() != 0 {
		t.Fatal("left music playing")
	}
}

//go:embed testdata/late-stream.aetext
var lateStream []byte

func TestScoreMissedBoundaryPrefillAndTimeout(t *testing.T) {
	source, err := aetext.Parse(lateStream, "late-stream.aetext")
	if err != nil {
		t.Fatal(err)
	}
	missed, _ := source.Field("frames")
	target, _ := source.Field("section")
	s, mx, score := scoreFixture(t)
	mx.Skip(60000)
	p := s.score
	late := func() {
		if err := p.prepare(s, p.score.Transitions[0], 1, nil); err != nil {
			t.Fatal(err)
		}
		c := &p.pending.cues[0]
		c.Memory = nil
		c.Stream = mix.NewStream(48000, 1, 4096)
		s.updateScore()
		if !s.MusicStatus().Waiting {
			t.Fatal("unprimed stream accepted")
		}
	}
	late()
	mx.Skip(36001)
	old := s.music
	p.pending.cues[0].Stream.Ring.Write(make([]float32, 2048))
	if a := s.MusicStatus(); a.Waiting || a.Boundary != 192000 || !mx.Started(old) {
		t.Fatal(a)
	}
	if err := s.CancelSection(1); err != nil {
		t.Fatal(err)
	}
	late()
	mx.Skip(int(missed.Int))
	if a := s.MusicStatus(); a.Next != "" || a.PrefillFailure != score || target.Str == "" || !strings.Contains(a.Message, target.Str) || !strings.Contains(a.Message, "timed out") || !mx.Started(old) || mx.Active() != 2 {
		t.Fatal(a)
	}
}

func TestScoreSaveRewindResume(t *testing.T) {
	s, mx, id := scoreFixture(t)
	if !s.Stem("drums", true, 0) {
		t.Fatal("layer")
	}
	mx.Skip(709)
	if err := s.PlayScore(id, "tower", 1); err != nil {
		t.Fatal(err)
	}
	sec := musicSection{}
	n := &aetext.Node{}
	if err := sec.Save(s.world, save.NewWriter(n, nil)); err != nil {
		t.Fatal(err)
	}
	k := s.Capture(nil)
	s.StopMusic(0)
	mx.Skip(4000)
	if err := sec.Load(s.world, save.NewReader(n, nil)); err != nil {
		t.Fatal(err)
	}
	mx.Skip(1)
	verify := func() {
		if s.score == nil || s.score.current == nil {
			t.Fatal("missing player")
		}
		v := s.score.current.ids
		if len(v) != 2 || mx.VoiceGain(v[1]) != 1 || mx.Position(v[0]) != float32(710)/48000 || s.MusicStatus().Next != "tower" {
			t.Fatalf("restored %v gain %v position %v", s.MusicStatus(), mx.VoiceGain(v[1]), mx.Position(v[0]))
		}
	}
	verify()
	s.world.SetReplaying(true)
	s.Restore(k)
	mx.Skip(10000)
	if mx.Active() != 0 {
		t.Fatal("replay emitted music")
	}
	s.world.SetReplaying(false)
	s.updateScore()
	mx.Skip(1)
	verify()
	n.SetField("phase", aetext.Int(-1))
	if err := sec.Load(s.world, save.NewReader(n, nil)); err == nil {
		t.Fatal("negative phase accepted")
	}
}

func TestScoreEmptySectionRoundTrip(t *testing.T) {
	s, mx, _, _ := stereoFixture(t)
	s.world.SetService(ServiceID, s)
	sec := musicSection{}
	n := &aetext.Node{}
	if err := sec.Save(s.world, save.NewWriter(n, nil)); err != nil {
		t.Fatal(err)
	}
	slot, err := save.Decode(save.Encode(&save.Doc{Sections: []save.Section{{ID: "audio.score", Version: 1, Node: n}}}), "slot")
	if err != nil {
		t.Fatal(err)
	}
	n = slot.Sections[0].Node
	if err := sec.ValidateSaved(n); err != nil {
		t.Fatal(err)
	}
	if err := sec.Load(s.world, save.NewReader(n, nil)); err != nil || mx.Active() != 0 {
		t.Fatal(err)
	}
	n.SetField("phase", aetext.Int(0))
	if err := sec.ValidateSaved(n); err == nil {
		t.Fatal("partial section accepted")
	}
}

func TestScoreMixFollowsAudibleSection(t *testing.T) {
	s, mx, id := scoreFixture(t)
	score := s.score.score
	score.Sections[2].Snapshot = MixConversation
	mx.Skip(3)
	if err := s.PlayScore(id, "end", 1); err != nil {
		t.Fatal(err)
	}
	mx.Skip(124)
	if s.MusicStatus().Section != "dock" || len(s.m.snapshots.layers) != 0 {
		t.Fatal("mix changed before marker")
	}
	mx.Skip(1)
	if s.MusicStatus().Section != "end" || !s.score.layer.Active() {
		t.Fatal("missing snapshot")
	}
	var buf [14400]float32
	mx.Mix(buf[:])
	if g, pcm := mx.BusGain(int(BusMusic)), buf[len(buf)-1]; g < .44999 || g > .45001 || pcm < .07954 || pcm > .07956 {
		t.Fatalf("gain=%v pcm=%v", g, pcm)
	}
	d := NewService(s.m, s.scene, engine.NewWorld("next"))
	d.world.SetService(ServiceID, d)
	defer d.close()
	transfer := s.HoldPortalMusic()
	s.close()
	transfer(d.world)
	if !d.score.layer.Active() || len(d.m.snapshots.layers) != 1 {
		t.Fatal("snapshot lost on transfer")
	}
	d.StopMusic(0)
	mx.Skip(24000)
	if len(d.m.snapshots.layers) != 0 || mx.BusGain(int(BusMusic)) != 1 {
		t.Fatal("leaked snapshot")
	}
	score.Sections[2].Snapshot = 255
	if score.Check(nil, nil) == nil {
		t.Fatal("invalid snapshot accepted")
	}
}

func TestScoreReplacementPrefillIsAtomic(t *testing.T) {
	s, mx, original := scoreFixture(t)
	mx.Skip(1024)
	old, from := s.music, s.score.current
	replacement := ids.NewAssetID()
	score := s.score.score
	delay := func() *mix.Stream {
		t.Helper()
		s.PauseAll(true)
		if err := s.beginScore(replacement, score, "end", 7, nil); err != nil {
			t.Fatal(err)
		}
		plan := s.score.pending
		if plan == nil {
			t.Fatal("missing replacement")
		}
		st := mix.NewStream(48000, 1, 4096)
		plan.cues[0].Memory = nil
		plan.cues[0].Stream = st
		s.PauseAll(false)
		s.updateScore()
		return st
	}
	delay()
	mx.Skip(1)
	if !mx.Started(old) || mx.Active() != 2 || s.score.current != from || s.score.id != original {
		t.Fatal("stopped music during prefill")
	}
	if err := s.PlayScore(original, "dock", 2); err != errScoreLocked {
		t.Fatal(err)
	}
	node := &aetext.Node{}
	if err := (musicSection{}).Save(s.world, save.NewWriter(node, nil)); err != nil {
		t.Fatal(err)
	}
	state, err := readMusic(node)
	if err != nil || state.ID != original || state.NextID != replacement || state.Section != "dock" || state.Next != "end" {
		t.Fatal(state, err)
	}
	mx.Skip(48000 * 9)
	if st := s.MusicStatus(); st.PrefillFailure != replacement || !strings.Contains(st.Message, "timed out") || st.Next != "" || !mx.Started(old) || mx.Active() != 2 {
		t.Fatal(st)
	}
	delay()
	if st := s.InspectMusic(); !st.PrefillFailure.IsZero() {
		t.Fatal("retry retained old failure", st)
	}
	if err := s.CancelSection(7); err != nil || s.score.current != from {
		t.Fatal("cancel", err)
	}
	st := delay()
	st.Ring.Write(make([]float32, 4096))
	s.updateScore()
	mx.Skip(32)
	if s.score.id != replacement || s.score.current == from || mx.Active() != 1 || mx.Started(old) {
		t.Fatal("did not switch all layers", mx.Active(), s.MusicStatus())
	}
}

func TestScoreRestoreWithoutOutput(t *testing.T) {
	s, _, _ := scoreFixture(t)
	silent := NewService(&Module{}, s.scene, engine.NewWorld("no audio"))
	defer silent.close()
	if err := silent.restoreMusic(s.musicState()); err != nil || silent.score != nil {
		t.Fatal("a disabled device must not prevent loading the game", err)
	}
}
