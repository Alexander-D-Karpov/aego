package editor

import (
	"bytes"
	"crypto/sha256"
	"math"
	"os"
	"testing"
	"time"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/audiosidecar"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/demos"
	"go.akarpov.ru/aego/editor/core/assetops"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/modules/audio/core/codec"
	"go.akarpov.ru/aego/modules/audio/core/codec/wav"
	"go.akarpov.ru/aego/modules/audio/core/edit"
	"go.akarpov.ru/aego/modules/audio/core/edit/codecsource"
	"go.akarpov.ru/aego/modules/audio/core/mix"
	"go.akarpov.ru/aego/scene"
)

func TestClipSelectionActionsAndHistory(t *testing.T) {
	pcm := make([]float32, 12000)
	for i := range pcm {
		pcm[i] = float32(i%16+1) / 32
	}
	f := newWorkingAudioFixtureWithSource(t, ".wav", false, wav.Encode(pcm, 48000, 1, wav.EncodeOptions{Float: true}))
	c, err := f.module.Clip(f.ed.Loader, f.id)
	if err != nil {
		t.Fatal(err)
	}
	p := f.plugin
	p.clip.bindWaveSource(f.ed.Docs, c)
	p.clip.selectAnchor, p.clip.selectEnd = 16, 32
	v := ClipView{ID: f.id, Path: f.doc.Path, source: c, Rate: 48000, Channels: 1, Frames: c.Art.Frames}
	j := f.doc.Metadata.Code
	before := bytes.Clone(j.Bytes())
	decoder, err := codec.Open(bytes.NewReader(f.source), v.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer decoder.Close()
	reader, err := codecsource.New(decoder)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		action      string
		first, last float32
	}{
		{"gain", 1.0 / 64, .25}, {"silence", 0, 0}, {"fade_in", 0, .5}, {"fade_out", 1.0 / 32, 0}, {"reverse", .5, 1.0 / 32}, {"normalize", .98 / 16, .98}, {"trim", 1.0 / 32, .5}, {"split", 1.0 / 32, .5}, {"loop", 1.0 / 32, .5}, {"beat", 1.0 / 32, .5},
	} {
		t.Run(tc.action, func(t *testing.T) {
			if err := p.editSelection(f.ed, v, tc.action, .5); err != nil {
				t.Fatal(err)
			}
			if tc.action == "normalize" {
				waitSourceAnalysis(t, p)
			}
			d, err := editSnapshot(f.ed, v)
			if err != nil {
				t.Fatal(err)
			}
			r := audioedit.Range{Start: 16, End: 32}
			if tc.action == "trim" && d.Trim != r || tc.action == "loop" && (d.Loop == nil || *d.Loop != r) || tc.action == "beat" && (len(d.Markers) != 1 || !d.Markers[0].Beat) || tc.action == "split" && d.SectionAt(18).Start != 16 {
				t.Fatal("missing edit", tc.action)
			}
			got, err := audioedit.RenderWindow(t.Context(), reader, d, r, 16)
			if err != nil || math.Abs(float64(got[0]-tc.first)) > 1e-6 || math.Abs(float64(got[15]-tc.last)) > 1e-6 {
				t.Fatal(tc.action, got, err)
			}
			after := bytes.Clone(j.Bytes())
			if bytes.Equal(after, before) || !j.Undo() || !bytes.Equal(before, j.Bytes()) || !j.Redo() || !bytes.Equal(after, j.Bytes()) || !j.Undo() {
				t.Fatal("edit was not one undoable step")
			}
		})
	}
	f.checkFiles(t, f.source, f.meta)
}

func TestWAVSelectionAndSFXAreIndependent(t *testing.T) {
	for _, action := range []string{"export", "sfx"} {
		t.Run(action, func(t *testing.T) {
			f, v := sourceAnalysisFixture(t)
			var history assetops.Ops
			var created string
			f.ed.CreateAssetSources = func(edits []pipeline.SourceEdit) ([]ids.AssetID, error) {
				created = edits[0].Path
				ids, err := history.CreateSources(f.ed, edits)
				if err != nil {
					t.Fatal(err)
				}
				return ids, err
			}
			if err := f.plugin.editSelection(f.ed, v, "gain", .5); err != nil {
				t.Fatal(err)
			}
			if err := f.plugin.editSelection(f.ed, v, action, 0); err != nil {
				t.Fatal(err)
			}
			waitSourceAnalysis(t, f.plugin)
			id, ok := f.ed.Pipeline.Lookup(created)
			if !ok || created == v.Path || id == v.ID {
				t.Fatal("no separate asset", created)
			}
			m, ok := f.ed.Pipeline.MetaOf(id)
			if !ok || m.AudioEdit || action == "sfx" && m.Settings.String("bus", "") != "sfx" {
				t.Fatal("unexpected WAV metadata")
			}
			body, err := f.ed.Pipeline.SourceBytes(created)
			if err != nil {
				t.Fatal(err)
			}
			decoder, err := codec.Open(bytes.NewReader(body), created)
			if err != nil {
				t.Fatal(err)
			}
			defer decoder.Close()
			pcm := make([]float32, 30)
			if n, err := decoder.Read(pcm); err != nil || n != len(pcm) || decoder.Info().Frames != 3000 || math.Abs(float64(pcm[0]-.125)) > 1e-4 {
				t.Fatal("wrong rendered selection", decoder.Info(), pcm, err)
			}
			if err := history.Undo(f.ed); err != nil {
				t.Fatal(err)
			}
			if b, _ := f.ed.Pipeline.SourceBytes(created); b != nil {
				t.Fatal("undo left WAV")
			}
			if err := history.Redo(f.ed); err != nil {
				t.Fatal(err)
			}
			if b, err := f.ed.Pipeline.SourceBytes(created); err != nil || !bytes.Equal(body, b) {
				t.Fatal("wrong WAV after redo", err)
			}
			if original, err := os.ReadFile(f.file); err != nil || !bytes.Equal(original, f.source) {
				t.Fatal("changed recording", err)
			}
			if raw, err := os.ReadFile(f.file + asset.MetaSuffix); err != nil || !bytes.Equal(raw, f.meta) {
				t.Fatal("changed edit metadata", err)
			}
		})
	}
}

func TestEditCompletionRefusesMovedSelection(t *testing.T) {
	f, v := sourceAnalysisFixture(t)
	before := bytes.Clone(f.doc.Metadata.Code.Bytes())
	for _, action := range []string{"normalize", "export", "sfx"} {
		f.ed.CreateAssetSources = func([]pipeline.SourceEdit) ([]ids.AssetID, error) { t.Fatal("stale export"); return nil, nil }
		if err := f.plugin.editSelection(f.ed, v, action, 0); err != nil {
			t.Fatal(err)
		}
		f.plugin.clip.selectAnchor++
		waitSourceAnalysis(t, f.plugin)
		if !bytes.Equal(before, f.doc.Metadata.Code.Bytes()) {
			t.Fatal("stale operation")
		}
	}
	if a, b := zoomWaveAt(0, 48000, 48000, .75, true); a != 18000 || b != 42000 {
		t.Fatal(a, b)
	}
}

func TestAuditionSelectionComparesEditedPCM(t *testing.T) {
	f, v := sourceAnalysisFixture(t)
	p := f.plugin
	p.clip.selectAnchor, p.clip.selectEnd = 500, 24500
	if err := p.editSelection(f.ed, v, "gain", .25); err != nil {
		t.Fatal(err)
	}
	if err := p.editSelection(f.ed, v, "loop", 0); err != nil {
		t.Fatal(err)
	}
	j := f.doc.Metadata.Code
	rev := j.Rev()
	for _, mode := range []string{"source", "audition", "seam"} {
		if err := p.auditionSelection(f.ed, v, mode); err != nil {
			t.Fatal(err)
		}
		waitWorkingAudio(t, f)
		if f.module.PreviewClip() != v.ID || p.activeEdit == nil {
			notice, _ := f.ed.LastNotice()
			t.Fatal("missing preview", mode, notice)
		}
		buf := make([]float32, 16000)
		f.module.Mixer().Mix(buf)
		var peak float64
		for _, x := range buf {
			peak = max(peak, math.Abs(float64(x)))
		}
		if mode == "source" && peak < .12 || mode != "source" && (peak < .02 || peak > .08) {
			t.Fatal(mode, peak)
		}
		if j.Rev() != rev {
			t.Fatal("preview created a history entry")
		}
		if err := f.module.SetPreviewPaused(true); err != nil || !p.activeEdit.live() {
			t.Fatal("paused preview lost ownership", err)
		}
		p.closeWorkingAudio(f.ed.Docs, f.doc.ID)
		if p.activeEdit != nil || f.module.PreviewClip() == v.ID {
			t.Fatal("closing the view left its preview running")
		}
		f.module.Mixer().Mix(buf)
	}
	f.checkFiles(t, f.source, f.meta)
}

func TestGloriousMorningRealLoopSeamAndReopen(t *testing.T) {
	data, err := os.ReadFile("../../../examples/platformer-stable/assets/audio/glorious-morning.ogg")
	if err != nil {
		t.Fatal(err)
	}
	f := newWorkingAudioFixtureWithSource(t, ".ogg", true, data)
	p := f.plugin
	c, err := f.module.Clip(f.ed.Loader, f.id)
	if err != nil {
		t.Fatal(err)
	}
	v := ClipView{ID: f.id, Path: f.doc.Path, source: c, Rate: c.Art.Rate, Channels: c.Art.Channels, Frames: c.Art.Frames}
	if v.Rate != 44100 || v.Channels != 2 || v.Frames < 102*44100 {
		t.Fatal(v.Rate, v.Frames)
	}
	p.clip.bindWaveSource(f.ed.Docs, c)
	t.Logf("original OGG %d channels, %d Hz, %d frames (%.6f seconds) sha256=%x", v.Channels, v.Rate, v.Frames, float64(v.Frames)/float64(v.Rate), sha256.Sum256(data))
	left, right := int64(0), v.Frames
	for range 5 {
		a, b := zoomWaveAt(left, right, v.Frames, float64(int64(101*v.Rate)-left)/float64(right-left), true)
		if b < 102*44100 || a > 100*44100 {
			break
		}
		left, right = a, b
	}
	if left > 100*44100 || right < 102*44100 || right-left >= v.Frames/2 {
		t.Fatal("selection outside zoom", left, right)
	}
	p.clip.waveStart, p.clip.waveEnd = left, right
	p.clip.selectAnchor, p.clip.selectEnd = 100*44100, 102*44100
	if err := p.editSelection(f.ed, v, "loop", 0); err != nil {
		t.Fatal(err)
	}
	j := f.doc.Metadata.Code
	raw := bytes.Clone(j.Bytes())
	if !j.Undo() || !j.Redo() || !bytes.Equal(raw, j.Bytes()) {
		t.Fatal("loop history")
	}
	if err := p.auditionSelection(f.ed, v, "seam"); err != nil {
		t.Fatal(err)
	}
	waitWorkingAudio(t, f)
	if p.activeEdit == nil {
		notice, _ := f.ed.LastNotice()
		t.Fatal("preview failed", notice)
	}
	buf := make([]float32, 2*f.module.Mixer().SampleRate())
	for i := 0; i < len(buf); i += 1024 {
		f.module.Mixer().Mix(buf[i:min(len(buf), i+1024)])
	}
	for _, at := range []int{len(buf)/2 - 2048, len(buf) / 2} {
		var peak float64
		for _, x := range buf[at : at+2048] {
			peak = max(peak, math.Abs(float64(x)))
		}
		if peak < .0001 || math.IsNaN(peak) {
			t.Fatal("silent loop edge", at, peak)
		}
		t.Log("rendered loop side", at, peak)
	}
	f.checkFiles(t, f.source, f.meta)
	if err = p.editSelection(f.ed, v, "fade_in", 0); err != nil {
		t.Fatal(err)
	}
	faded := bytes.Clone(j.Bytes())
	if !j.Undo() || !bytes.Equal(raw, j.Bytes()) || !j.Redo() || !bytes.Equal(faded, j.Bytes()) {
		t.Fatal("fade history")
	}
	if err = p.editSelection(f.ed, v, "beat", 0); err != nil {
		t.Fatal(err)
	}
	meta, err := pipeline.ParseMeta(j.Bytes(), f.doc.Metadata.Path)
	if err != nil {
		t.Fatal(err)
	}
	changes := meta.Settings.Clone()
	changes["bus"] = aetext.Ident("music")
	p.write(f.ed, meta.Settings, changes)
	raw = bytes.Clone(j.Bytes())
	if err = p.auditionSelection(f.ed, v, "audition"); err != nil {
		t.Fatal(err)
	}
	waitWorkingAudio(t, f)
	window := make([]float32, len(buf)*2)
	for at := 0; at < len(window); at += 1024 {
		f.module.Mixer().Mix(window[at:min(at+1024, len(window))])
	}
	peak := func(s []float32) float64 {
		p := 0.0
		for _, x := range s {
			p = max(p, math.Abs(float64(x)))
		}
		return p
	}
	lo, hi := peak(window[:4096]), peak(window[len(window)-4096:])
	if !(lo < .05 && hi > .10) {
		t.Fatal("wrong fade envelope", lo, hi)
	}
	t.Log("audition fade peaks", lo, hi)
	batch, err := f.ed.Pipeline.SaveAudioMetadata(f.doc.Metadata.Path, sha256.Sum256(f.meta), raw, func() bool { return true })
	if err != nil || batch == nil {
		t.Fatal(err)
	}
	f.ed.ApplyBatch(batch)
	original, err := f.ed.Pipeline.AudioRecording(v.ID)
	if err != nil || original == nil || !bytes.Equal(original.Data, data) {
		t.Fatal("lost original", err)
	}
	saved, err := f.ed.Pipeline.SourceBytes(f.doc.Metadata.Path)
	if err != nil {
		t.Fatal(err)
	}
	d, present, err := audiosidecar.Decode(saved, v.Path)
	if err != nil || !present || d.Loop == nil || d.Loop.Start != 100*44100 || d.Loop.End != 102*44100 {
		t.Fatal("wrong saved loop", err)
	}
	if len(d.Markers) != 1 || !d.Markers[0].Beat || d.Markers[0].Frame != d.Loop.Start {
		t.Fatal("missing beat")
	}
	artifact, ok := f.ed.Pipeline.PrimaryArtifact(v.ID)
	if !ok {
		t.Fatal("missing effective audio")
	}
	encoded, err := f.ed.Pipeline.Artifacts().ReadFile(artifact.Path)
	if err != nil {
		t.Fatal(err)
	}
	cooked, err := asset.DecodeAudio(encoded)
	if err != nil || cooked.LoopStart != d.Loop.Start || cooked.LoopEnd != d.Loop.End || cooked.Bus != "music" {
		t.Fatal("wrong playback metadata", err)
	}
	t.Logf("%s %d Hz, frames [%d, %d), source %x", v.Path, v.Rate, d.Loop.Start, d.Loop.End, sha256.Sum256(original.Data))
	if err = f.ed.Docs.ReloadScript(f.doc.Metadata); err != nil {
		t.Fatal(err)
	}
	if err = f.module.StopPreview(); err != nil {
		t.Fatal(err)
	}
	f.module.Mixer().Mix(nil)
	if err = f.ed.Docs.CloseAsset(v.ID, false); err != nil {
		t.Fatal(err)
	}
	reopened, err := f.ed.OpenAsset(v.ID)
	if err != nil || reopened == nil || reopened == f.doc || reopened.Dirty() || !bytes.Equal(reopened.Metadata.Code.Bytes(), saved) {
		t.Fatal("reopen", err)
	}
	f.doc = reopened
	verifyReopenedSourceLoop(t, f)
	c, err = p.clip.original(f.ed.Pipeline, v.ID)
	if err != nil || c == nil || !bytes.Equal(c.Art.Data, data) {
		t.Fatal("recording after reopening", err)
	}
	v.source = c
	p.clip.bindWaveSource(f.ed.Docs, c)
	p.clip.selectAnchor, p.clip.selectEnd = 100*44100, 102*44100
	if err = p.editSelection(f.ed, v, "gain", .5); err != nil {
		t.Fatal(err)
	}
	if err = p.prepareWorkingAudio(f.ed, f.module, f.doc, true); err != nil {
		t.Fatal(err)
	}
	waitWorkingAudio(t, f)
	if f.module.PreviewClip() != v.ID {
		notice, _ := f.ed.LastNotice()
		t.Fatal("second generation failed", notice)
	}
	if _, _, memory := f.module.PreviewMemorySeekRange(); memory {
		t.Fatal("long edit was fully decoded")
	}
	if err = f.module.SetPreviewPaused(true); err != nil {
		t.Fatal(err)
	}
	mx := f.module.Mixer()
	mx.Mix(nil)
	v.Playing = true
	for _, second := range []int64{100, 4, 101} {
		if err = p.seekAudioPreview(f.module, v, second*44100); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.Now().Add(10 * time.Second)
	for f.module.PreviewStreamSeekPending() && time.Now().Before(deadline) {
		if !f.ed.Engine.Step(demos.Base{}) {
			t.Fatal(f.ed.Engine.Err())
		}
		time.Sleep(time.Millisecond)
	}
	if f.module.PreviewStreamSeekPending() {
		t.Fatal("long edit seek timed out")
	}
	if err = f.module.TakePreviewStreamSeekError(); err != nil {
		t.Fatal(err)
	}
	if pos, playing := f.module.PreviewPosition(); !playing || math.Abs(float64(pos)-101) > .0001 {
		t.Fatal("long edit frame", pos)
	}
	// The unsaved edit applies a further half gain to the samples baked before reopening.
	sequential, err := codec.Open(bytes.NewReader(cooked.Data), "")
	if err != nil {
		t.Fatal(err)
	}
	defer sequential.Close()
	if err = sequential.SeekFrame(101*44100 - 1); err != nil {
		t.Fatal(err)
	}
	samples := make([]float32, 256)
	if n, err := sequential.Read(samples); err != nil || n != 128 {
		t.Fatal(n, err)
	}
	ref, err := mix.New(mix.Config{SampleRate: mx.SampleRate(), Channels: 2, Voices: audio.Voices, Buses: audio.BusDescs()})
	if err != nil {
		t.Fatal(err)
	}
	voice := ref.Play(mix.PlayParams{Memory: &mix.Memory{PCM: samples, Rate: 44100, Channels: 2}, Bus: int(audio.BusUI), Gain: cooked.Gain * .5})
	if !voice.Valid() || !ref.SeekMemory(voice, 1) || f.module.SetPreviewPaused(false) != nil {
		t.Fatal("cannot compare edited stream")
	}
	got, want := make([]float32, 128), make([]float32, 128)
	mx.Mix(got)
	ref.Mix(want)
	if peak(want) < .001 {
		t.Fatal("empty reference")
	}
	for i, x := range got {
		if math.Abs(float64(x-want[i])) > .001 {
			t.Fatalf("edited sample %d = %g, want %g", i, x, want[i])
		}
	}
	t.Log("after seek to 101s unsaved and reference peaks", peak(got), peak(want))
	if !reopened.Metadata.Code.Undo() || reopened.Dirty() {
		t.Fatal("second edit undo")
	}
	external, err := pipeline.ParseMeta(saved, reopened.Metadata.Path)
	if err != nil {
		t.Fatal(err)
	}
	external.Settings["gain"] = aetext.Float64(.54321)
	next := asset.MarshalSourceMeta(external)
	writeExternal := func(body []byte) {
		t.Helper()
		if err := os.WriteFile(f.file+asset.MetaSuffix, body, 0644); err != nil {
			t.Fatal(err)
		}
	}
	writeExternal(next)
	reloaded, conflicts := f.ed.Docs.CheckExternalScripts()
	if len(reloaded) != 1 || len(conflicts) != 0 || reloaded[0] != reopened.Metadata || !bytes.Equal(reopened.Metadata.Code.Bytes(), next) {
		t.Fatal("external reload", len(reloaded), len(conflicts))
	}
	if err = p.editSelection(f.ed, v, "gain", .66); err != nil {
		t.Fatal(err)
	}
	unsaved := bytes.Clone(reopened.Metadata.Code.Bytes())
	writeExternal(saved)
	reloaded, conflicts = f.ed.Docs.CheckExternalScripts()
	if len(reloaded) != 0 || len(conflicts) != 1 || conflicts[0] != reopened.Metadata || !bytes.Equal(reopened.Metadata.Code.Bytes(), unsaved) {
		t.Fatal("edit lost on conflict")
	}
	if body, err := os.ReadFile(f.file); err != nil || !bytes.Equal(body, data) {
		t.Fatal("OGG modified", err)
	}
}

func verifyReopenedSourceLoop(t *testing.T, f *workingAudioFixture) {
	t.Helper()
	level := scene.New(f.types, f.ed.Loader, scene.Options{})
	h := level.Create(level.Root(), "Music")
	src := scene.Add[audio.AudioSource2D](level, h)
	*src = audio.DefaultSource()
	src.Clip.ID, src.Loop, src.Output = f.id, true, "music"
	level.Flush()
	level.UpdateTransforms()
	ctx := &module.AttachContext{World: engine.NewWorld("music"), Scene: level, Play: true}
	if err := f.module.AttachWorld(ctx); err != nil {
		t.Fatal(err)
	}
	mx := f.module.Mixer()
	service := audio.Of(ctx.World)
	defer func() {
		service.StopSource(h, 0)
		mx.Mix(nil)
		f.module.DetachWorld(ctx)
	}()
	snd := service.PlaySource(h)
	if snd == 0 {
		t.Fatal("AudioSource2D failed to start")
	}
	var previous int
	read := func(second int) [256]float32 {
		t.Helper()
		target := second * mx.SampleRate()
		mx.Skip(target - previous)
		before := service.Position(snd)
		if math.Abs(float64(before)-float64(second)) > .0001 {
			t.Fatal("skipped position", before, second)
		}
		var pcm [256]float32
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			mx.Mix(pcm[:])
			if service.Position(snd) > before {
				if mx.Stats(int(audio.BusMusic)).Voices != 1 || mx.Stats(int(audio.BusMusic)).RMS[0] < .0001 {
					t.Fatal("expected music output", mx.Stats(int(audio.BusMusic)))
				}
				previous = target + len(pcm)/2
				return pcm
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("no audio decoded", second)
		return pcm
	}
	a, b := read(101), read(103)
	var mismatch float64
	for i := range a {
		mismatch = max(mismatch, math.Abs(float64(a[i]-b[i])))
	}
	if math.IsNaN(mismatch) || mismatch > .0001 {
		t.Fatal("effective loop mismatch", mismatch, a[:5], b[:5])
	}
	t.Logf("AudioSource2D 101s vs 103s, 128 stereo frames, max delta %.8g", mismatch)
}
