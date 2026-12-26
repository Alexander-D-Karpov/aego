//go:build !js

package recording

import (
	"context"
	"encoding/csv"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/format/capture"
	"go.akarpov.ru/aego/format/matroska"
	"go.akarpov.ru/aego/modules/audio/core/codec/wav"
	"go.akarpov.ru/aego/vfs/osfs"
)

type bars struct{ fail error }

func (b bars) Render(_ context.Context, row capture.Frame, img *image.RGBA, pcm []int16) error {
	if row.Index == 1 && b.fail != nil {
		return b.fail
	}
	for y := range img.Rect.Dy() {
		for x := range img.Rect.Dx() {
			img.SetRGBA(x, y, color.RGBA{uint8(row.Index), uint8(11 * y), uint8(2 * x), 255})
		}
	}
	for j := range pcm {
		pcm[j] = int16(1+j%2) * 8192
	}
	return nil
}
func makePlan(t *testing.T, audio bool) capture.Plan {
	t.Helper()
	cfg := capture.Config{Format: matroska.Format{Width: 32, Height: 18}, FPS: media.Rate{Num: 30000, Den: 1001}, In: 3*media.Second + media.Second/7, Out: 4 * media.Second}
	if audio {
		cfg.Format.Rate = 48000
		cfg.Format.Channels = 2
	}
	p, err := capture.NewPlan(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return p
}
func open(t *testing.T, path string) *os.File {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}
func TestFrameFolderAndMovie(t *testing.T) {
	dir := t.TempDir()
	p := makePlan(t, true)
	seq := filepath.Join(dir, "take")
	if err := ExportFrames(t.Context(), seq, p, bars{}, nil); err != nil {
		t.Fatal(err)
	}
	table, err := csv.NewReader(open(t, filepath.Join(seq, "frames.csv"))).ReadAll()
	if err != nil || len(table) != p.Frames()+1 {
		t.Fatal(err, len(table))
	}
	for i, r := range table[1:] {
		img, err := png.Decode(open(t, filepath.Join(seq, r[0])))
		if err != nil {
			t.Fatal(err)
		}
		want := color.RGBA{uint8(i), 187, 62, 255}
		if c := color.RGBAModel.Convert(img.At(31, 17)); c != want {
			t.Fatal(i, c, want)
		}
		frame, _ := p.Frame(i)
		for k, v := range map[int]int64{1: frame.PTS, 3: int64(frame.At), 4: frame.FirstSample, 5: frame.EndSample} {
			if r[k] != strconv.FormatInt(v, 10) {
				t.Fatal(i, r, frame)
			}
		}
		if i+1 < p.Frames() && table[i+2][1] != r[2] {
			t.Fatal("PTS discontinuity", i)
		}
	}
	if table[p.Frames()][2] != strconv.FormatInt(p.DurationNS(), 10) {
		t.Fatal("wrong cut")
	}
	dec, err := wav.Open(open(t, filepath.Join(seq, "soundtrack.wav")))
	if err != nil {
		t.Fatal(err)
	}
	defer dec.Close()
	if i := dec.Info(); i.Frames != p.Samples() || i.Channels != 2 || i.SampleRate != 48000 {
		t.Fatal(i)
	}
	if err = dec.SeekFrame(p.Samples() - 1); err != nil {
		t.Fatal(err)
	}
	var stereo [2]float32
	n, err := dec.Read(stereo[:])
	if n != 1 || (err != nil && !errors.Is(err, io.EOF)) || stereo != [2]float32{.25, .5} {
		t.Fatal(n, err, stereo)
	}
	dest := filepath.Join(dir, "take.mkv")
	if err = ExportMovie(t.Context(), dest, p, bars{}, nil); err != nil {
		t.Fatal(err)
	}
	f := open(t, dest)
	st, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	movie, err := matroska.Open(f, st.Size())
	if err != nil {
		t.Fatal(err)
	}
	if movie.Duration() != p.DurationNS() || movie.Samples() != p.Samples() || movie.Frames() != p.Frames() {
		t.Fatal(movie.Duration(), movie.Samples(), movie.Frames())
	}
	for _, i := range []int{0, 12, p.Frames() - 1} {
		row, _ := p.Frame(i)
		if movie.FrameAt(row.PTS) != i {
			t.Fatal(row)
		}
		if _, err = movie.Decode(i); err != nil {
			t.Fatal(err)
		}
	}
	silent := filepath.Join(dir, "silent")
	if err = ExportFrames(t.Context(), silent, makePlan(t, false), bars{}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(silent, "soundtrack.wav")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestFailureLeavesOnlyOriginal(t *testing.T) {
	for name, export := range map[string]func(context.Context, string, capture.Plan, capture.Source, func(capture.Progress)) error{"frames": ExportFrames, "movie": ExportMovie} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			dest := filepath.Join(dir, "take")
			p := makePlan(t, true)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			err := export(ctx, dest, p, bars{}, func(progress capture.Progress) {
				if progress.Total == progress.Frames {
					cancel()
				}
			})
			if !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
			full := errors.New("disk full")
			if err = export(t.Context(), dest, p, bars{full}, nil); !errors.Is(err, full) {
				t.Fatal(err)
			}
			if err = export(t.Context(), filepath.Join(dir, "missing", "out"), p, bars{}, nil); !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
			err = export(t.Context(), dest, p, bars{}, func(progress capture.Progress) {
				if progress.Frames == 1 {
					if x := os.WriteFile(dest, []byte("mine"), 0600); x != nil {
						t.Fatal(x)
					}
				}
			})
			if !errors.Is(err, os.ErrExist) {
				t.Fatal(err)
			}
			if err = export(t.Context(), dest, p, bars{}, nil); !errors.Is(err, os.ErrExist) {
				t.Fatal(err)
			}
			files, err := os.ReadDir(dir)
			if err != nil || len(files) != 1 {
				t.Fatal(err, files)
			}
			if b, err := os.ReadFile(dest); err != nil || string(b) != "mine" {
				t.Fatal(err, b)
			}
		})
	}
}

func TestCancelOnFlush(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	dest := filepath.Join(dir, "shot.png")
	err := osfs.PublishFile(ctx, dest, func(f *os.File) error {
		if _, err := f.WriteString("not ready"); err != nil {
			return err
		}
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err = SavePNG(t.Context(), dest, image.NewRGBA(image.Rect(0, 0, 32, 18))); err != nil {
		t.Fatal(err)
	}
	if _, err = png.Decode(open(t, dest)); err != nil {
		t.Fatal(err)
	}
}
