package editor

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"io"
	"slices"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/format/matroska"
	"go.akarpov.ru/aego/format/sequence"
	"go.akarpov.ru/aego/modules/audio/core/codec/wav"
)

type cutSources struct {
	wave           []byte
	movie          []byte
	opened, closed int
}

func (*cutSources) Sequence(ids.AssetID) ([]byte, bool)            { return nil, false }
func (s *cutSources) Audio(ids.AssetID) ([]byte, bool)             { return s.wave, len(s.wave) > 0 }
func (s *cutSources) Video(ids.AssetID) (asset.VideoSource, error) { return s, nil }
func (s *cutSources) Size() int64                                  { return int64(len(s.movie)) }
func (s *cutSources) Poster(context.Context) ([]byte, error)       { return nil, nil }
func (s *cutSources) Open(context.Context) (*matroska.Clip, io.Closer, error) {
	m, err := matroska.Open(bytes.NewReader(s.movie), s.Size())
	if err != nil {
		return nil, nil, err
	}
	s.opened++
	return &matroska.Clip{Movie: m, In: matroska.Second / 20, Out: matroska.Second / 10, Poster: 1, Loop: true}, s, nil
}
func (s *cutSources) Close() error { s.closed++; return nil }

func TestTakeMediaSampleClock(t *testing.T) {
	const rate = 48000
	ctx := t.Context()
	s := &cutSources{}
	buf := matroska.NewBuffer(1 << 20)
	w, err := matroska.NewWriter(buf, matroska.Format{Width: 16, Height: 16, Rate: rate, Channels: 2})
	if err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		pic := image.NewRGBA(image.Rect(0, 0, 16, 16))
		for y := range 16 {
			for x := range 16 {
				pic.SetRGBA(x, y, color.RGBA{R: uint8(255 * i), B: uint8(255 * (1 - i)), A: 255})
			}
		}
		if err = w.Frame(int64(i)*matroska.Second/20, pic); err != nil {
			t.Fatal(err)
		}
		pcm := make([]int16, 2*rate/20)
		if i == 1 {
			pcm[0], pcm[1], pcm[2*2357] = 2600, -900, 1111
		}
		if err = w.Audio(pcm); err != nil {
			t.Fatal(err)
		}
	}
	if err = w.Close(matroska.Second / 10); err != nil {
		t.Fatal(err)
	}
	s.movie = buf.Bytes()
	var wave bytes.Buffer
	file, err := wav.NewPCM16(&wave, rate, 1, 4)
	if err != nil {
		t.Fatal(err)
	}
	if err = file.WriteFrames([]int16{9000, 8000, 4000, -8000}); err != nil {
		t.Fatal(err)
	}
	if err = file.Finish(); err != nil {
		t.Fatal(err)
	}
	s.wave = asset.EncodeAudio(&asset.AudioArtifact{Format: asset.AudioWAV, Rate: rate, Channels: 1, Gain: .5, Frames: 4, Data: wave.Bytes()})
	id, vid, snd := ids.NewAssetID(), ids.NewAssetID(), ids.NewAssetID()
	const tick = media.Second / rate
	speed := media.Rate{Num: 1, Den: 1}
	score := sequence.Score{Duration: media.Second, Rate: media.Rate{Num: 30, Den: 1}, Iterations: 1,
		Roles: []sequence.Role{{ID: "Output", Kind: "screen"}},
		Tracks: []sequence.Track{
			{ID: "Feed", Role: "Output", Kind: "video", Property: "image", Clips: []sequence.Clip{{ID: "Insert", Asset: vid, Window: sequence.Window{Start: 7 * tick, End: media.Second, Speed: speed}}}},
			{ID: "Speaker", Role: "Output", Kind: "voice", Property: "line", Clips: []sequence.Clip{{ID: "Take", Asset: snd, Window: sequence.Window{Start: 6 * tick, End: 9 * tick, In: tick, Speed: speed}}}},
		}}
	p, err := sequence.Compile(score)
	if err != nil {
		t.Fatal(err)
	}
	m, err := bindMedia(p, id, s, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	whole := make([]int16, 2*5000)
	if err = m.mix(ctx, rate, 0, whole); err != nil {
		t.Fatal(err)
	}
	want := make([]int16, len(whole))
	copy(want[12:], []int16{4000, 4000, 4600, 1100, -4000, -4000})
	for _, i := range []int{2407, 4807} {
		want[2*i], want[2*i+1] = 2600, -900
	}
	for _, i := range []int{2364, 4764} {
		want[2*i] = 1111
	}
	for i, v := range whole {
		if v != want[i] {
			t.Fatalf("interleaved %d got %d want %d", i, v, want[i])
		}
	}
	// Read out of order, splitting at the exact cut and in the middle of a PCM block.
	for _, a := range [][2]int64{{2106, 2501}, {0, 7}, {7, 36}, {6, 9}, {3684, 4981}} {
		out := make([]int16, 2*(a[1]-a[0]))
		if err = m.mix(ctx, rate, a[0], out); err != nil || !slices.Equal(out, whole[2*a[0]:2*a[1]]) {
			t.Fatal(a, err)
		}
	}
	still, err := m.picture(ctx, sequence.Sample{Asset: vid, Source: 0})
	if err != nil {
		t.Fatal(err)
	}
	same, err := m.picture(ctx, sequence.Sample{Asset: vid, Source: 1})
	if err != nil || same != still {
		t.Fatal("decoder replaced the current frame", err)
	}
	if red, _, blue, _ := still.At(0, 0).RGBA(); red < 50000 || blue > 10000 {
		t.Fatal("untrimmed frame")
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if !errors.Is(m.mix(cctx, rate, 0, whole), context.Canceled) {
		t.Fatal("cancel ignored")
	}
	if err = m.close(); err != nil || s.opened != 1 || s.closed != 1 {
		t.Fatal(err, s.opened, s.closed)
	}
	if err = m.close(); err != nil || s.closed != 1 {
		t.Fatal(err, s.closed)
	}
	score.Tracks[0].Clips[0].MuteVideo = true
	score.Tracks[1].Clips[0].Mix.Pan = 1
	panned, err := sequence.Compile(score)
	if err != nil {
		t.Fatal(err)
	}
	dub, err := bindMedia(panned, id, s, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	defer dub.close()
	sample := make([]int16, 8)
	if err := dub.mix(ctx, rate, 6, sample); err != nil || !slices.Equal(sample, []int16{0, 4000, 0, 2000, 0, -4000, 0, 0}) {
		t.Fatal("dub over muted video", sample, err)
	}
	s.wave = nil
	if _, err := bindMedia(p, id, s, nil, true); err == nil {
		t.Fatal("missing audio accepted")
	}
	if _, err := bindMedia(p, id, s, nil, false); err != nil {
		t.Fatal(err)
	}
}
