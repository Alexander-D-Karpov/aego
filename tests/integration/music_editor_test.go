package integration

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/app/edit"
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/audiosidecar"
	"go.akarpov.ru/aego/asset/loader"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/editor/core/dataedit"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/modules/audio/core/edit"
	"go.akarpov.ru/aego/project"
)

type stationScore struct {
	score, pulse ids.AssetID
	pcm          [32]byte
}

func editStationScore(t *testing.T, p *project.Project) stationScore {
	t.Helper()
	session, err := edit.Open(p, edit.Config{Headless: true, NoWatch: true, Logger: log.Nop(), OpenPath: "scenes/main.aescene"})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	session.Step()
	ed := session.App.Context()
	var fixture stationScore
	const path = "assets/music/pressure.wav"
	fixture.pulse, _ = session.Pipeline.Lookup(path)
	fixture.score, _ = session.Pipeline.Lookup("assets/music/station.aedata")
	clip, err := ed.OpenAsset(fixture.pulse)
	if err != nil || clip.Metadata == nil || clip.Handler != "audio.clip" {
		t.Fatal("audio document", err)
	}
	file := filepath.Join(p.Root, path)
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	document, err := audioedit.New(audioedit.Source{AssetID: fixture.pulse.String(), Path: path, SHA256: fmt.Sprintf("%x", sha256.Sum256(raw)), Codec: "wav", SampleRate: 48000, Channels: 1, Frames: 192000})
	if err != nil {
		t.Fatal(err)
	}
	audioedit.SetLoop(&document, &audioedit.Range{Start: 24000, End: 120000})
	document.BPM, document.BeatsPerBar = 120, 4
	meta, err := audiosidecar.Encode(clip.Metadata.Code.Bytes(), path, document)
	if err != nil {
		t.Fatal(err)
	}
	clip.Metadata.Code.ReplaceSnapshot(meta, false)
	if err = ed.SaveAsset(clip); err != nil || clip.Dirty() {
		t.Fatal("save edited loop", err)
	}
	if got, err := os.ReadFile(file); err != nil || !bytes.Equal(raw, got) {
		t.Fatal("changed source audio", err)
	}

	doc, err := ed.OpenAsset(fixture.score)
	if err != nil {
		t.Fatal(err)
	}
	model, ok := doc.Binding.Model.(*dataedit.Doc)
	if !ok {
		t.Fatal("score did not open as a typed document")
	}
	set := func(field string, index int, member string, v schema.Value) {
		t.Helper()
		fd, ok := model.Type.Field(field)
		if !ok {
			t.Fatal(field)
		}
		list := model.Value(fd)
		row := list.List[index].Obj
		desc, ok := ed.Types.Schema().ByID(row.Type)
		if !ok {
			t.Fatal(row.Type)
		}
		for i, f := range desc.Fields {
			if f.Name == member {
				row.Fields[i] = v
				if err := model.Set(fd, list, true); err != nil {
					t.Fatal(err)
				}
				return
			}
		}
		t.Fatal("missing field", field, member)
	}
	set("sections", 1, "snapshot", schema.Enum(int64(audio.MixConversation)))
	set("transitions", 0, "fade", schema.Float32(.25))
	if err := ed.SaveAsset(doc); err != nil || doc.Dirty() {
		t.Fatal("score save", err)
	}
	return fixture
}

func (f stationScore) render(t *testing.T, e *engine.Engine, l *loader.Loader, driver engine.App) [32]byte {
	t.Helper()
	for range 10 {
		if !e.Step(driver) {
			t.Fatal(e.Err())
		}
	}
	data, ok := l.Audio(f.pulse)
	if !ok {
		t.Fatal("missing score dependency")
	}
	clip, err := asset.DecodeAudio(data)
	if err != nil || clip.Bus != "music" || clip.LoopStart != 24000 || clip.LoopEnd != 120000 {
		t.Fatalf("bad score loop, bus or metadata: %v", err)
	}
	s := audio.Of(e.MainWorld())
	if got := s.MusicStatus(); got.Section != "watch" || got.Next != "" {
		t.Fatal("entry", got)
	}
	mx := audio.ModuleOf(e).Mixer()
	if mx.SampleRate() != 48000 {
		t.Fatalf("expected 48 kHz, got %d", mx.SampleRate())
	}
	if err = s.PlayScore(f.score, "alarm", 2); err != nil {
		t.Fatal(err)
	}
	if got := s.MusicStatus(); got.Section != "alarm" {
		t.Fatal("alarm", got)
	}
	// The headless audio pump runs on Step. Render its next blocks with no wall time.
	buf := make([]float32, mx.Block()*2)
	digest := sha256.New()
	block := make([]byte, 0, 4*len(buf))
	var peak float32
	for frames := 0; frames < 216000; {
		n := min(len(buf)/2, 216000-frames)
		mx.Mix(buf[:n*2])
		frames += n
		if frames <= 48000 {
			continue
		}
		block = block[:0]
		for _, v := range buf[:n*2] {
			if !(v >= -1 && v <= 1) {
				t.Fatal("invalid PCM", v)
			}
			peak = max(peak, v, -v)
			block = binary.LittleEndian.AppendUint32(block, math.Float32bits(v))
		}
		digest.Write(block)
	}
	if gain := mx.BusGain(int(audio.BusMusic)); math.Abs(float64(gain)-.45) > .0001 || peak < .001 {
		t.Fatalf("music bus %v, PCM peak %v", gain, peak)
	}
	if pos := s.Position(s.CurrentMusic()); math.Abs(float64(pos)-.5) > .0001 {
		t.Fatalf("expected second wrap to 0.5s, got %v", pos)
	}
	if err = s.PlayScore(f.score, "calm", 2); err != nil {
		t.Fatal(err)
	}
	got := s.MusicStatus()
	if got.Next != "calm" || got.Boundary != mx.Transport()+72000 {
		t.Fatal(got, mx.Transport())
	}
	result := [32]byte(digest.Sum(nil))
	t.Logf("station music peak %.6f, PCM %x", peak, result)
	return result
}

func editedStation(t *testing.T) (*project.Project, stationScore) {
	t.Helper()
	isolatedReadingProfile(t)
	root := copyExample(t, "last-signal")
	p, err := project.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	fixture := editStationScore(t, p)
	app := openAt(t, root)
	fixture.pcm = fixture.render(t, app.Engine, app.Loader, app.Driver())
	return p, fixture
}

func TestMusicEditorToGame(t *testing.T) {
	editedStation(t)
}
