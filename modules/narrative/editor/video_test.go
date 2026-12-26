package editor

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"io"
	"os"
	"testing"
	"time"

	"go.akarpov.ru/aego/asset"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/matroska"
	"go.akarpov.ru/aego/format/sequence"
)

type moviePreview struct {
	movie *matroska.Movie
	jpeg  []byte
}

func (m moviePreview) Size() int64                            { return 1024 }
func (m moviePreview) Poster(context.Context) ([]byte, error) { return m.jpeg, nil }
func (m moviePreview) Open(context.Context) (*matroska.Clip, io.Closer, error) {
	return &matroska.Clip{Movie: m.movie, Out: m.movie.Duration()}, nil, nil
}

func TestVideoDocumentHistoryAndInsert(t *testing.T) {
	timeline := openTimeline(t, `sequence version=1 {
 duration=705600000 fps=30
 role id="Panel" {kind="screen"}
 track id="Film" {kind="video" role="Panel" property="Feed"}
 track id="Voice" {kind="subtitle" role="Panel" property="caption"
    clip id="Station" {start=70560000 end=77616000 text="radio.storm"}
 }
 }`)
	docs := timeline.ed.Docs
	b := matroska.NewBuffer(1 << 20)
	w, err := matroska.NewWriter(b, matroska.Format{Width: 18, Height: 12})
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 18, 12))
	for i, ns := range []int64{0, 30_000_000, 150_000_000, 400_000_000} {
		for j := 0; j < len(img.Pix); j += 4 {
			img.Pix[j] = byte(40 * i)
			img.Pix[j+3] = 255
		}
		if err := w.Frame(ns, img); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(matroska.Second); err != nil {
		t.Fatal(err)
	}
	movie, err := matroska.Open(bytes.NewReader(b.Bytes()), int64(len(b.Bytes())))
	if err != nil {
		t.Fatal(err)
	}
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, img, nil); err != nil {
		t.Fatal(err)
	}
	src := moviePreview{movie, jpg.Bytes()}
	meta := asset.NewSourceMeta("video", 1, asset.ImportSettings{"unrelated": aetext.Int(42)})
	req := document.AssetRequest{Path: "assets/film.mkv", Kind: asset.ArtVideo, Asset: meta.ID}
	path := docs.Abs(req.Path)
	if err := document.WriteAtomic(path, b.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := document.WriteAtomic(path+".meta", asset.MarshalSourceMeta(meta)); err != nil {
		t.Fatal(err)
	}
	open := func() *videoView {
		doc, err := docs.OpenAsset(req)
		if err != nil || doc.Handler != videoHandler || doc.Icon != "file.video" || doc.Metadata == nil || doc.Source != nil {
			t.Fatal("document", doc, err)
		}
		v := doc.View.(*videoView)
		if err := v.player.Prepare(t.Context(), src, 3*time.Second); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(v.close)
		end := time.Now().Add(4 * time.Second)
		for v.player.Poll().Phase != matroska.Ready {
			if time.Now().After(end) || v.player.Status().Err != nil {
				t.Fatal(v.player.Status())
			}
			time.Sleep(time.Millisecond)
		}
		if err := v.readSettings(v.player.Clip()); err != nil {
			t.Fatal(err)
		}
		return v
	}
	v := open()
	if movieRate(v.player.Clip()) != "VFR" || v.out != matroska.Second {
		t.Fatal("metadata", v.out)
	}
	if err := v.seekFrame("#4"); err != nil || v.player.Status().Position != 400_000_000 {
		t.Fatal("seek", err)
	}
	for _, bad := range []string{"-1", "0", " 5", "1.2", "end"} {
		if err := v.seekFrame(bad); err == nil || v.player.Status().Position != 400_000_000 {
			t.Fatal("invalid frame", bad)
		}
	}
	strip := movieStrip{source: src}
	strip.prepare(4)
	for i := range 4 {
		select {
		case item := <-strip.ready:
			if item.index != i || item.img == nil || int(item.img.Pix[0]) < 40*i-4 || int(item.img.Pix[0]) > 40*i+4 {
				t.Fatal("wrong thumbnail", i)
			}
		case <-time.After(time.Second):
			t.Fatal("missing thumbnail")
		}
	}
	strip.close()
	for _, p := range []struct {
		index int
		ns    int64
	}{{3, 400_000_000}, {2, 150_000_000}, {1, 30_000_000}, {0, 0}, {-1, 0}, {1, 30_000_000}} {
		v.step(p.index)
		deadline := time.Now().Add(3 * time.Second)
		for v.player.Poll().Phase != matroska.Paused {
			if time.Now().After(deadline) || v.player.Status().Err != nil {
				t.Fatal("step stalled", v.player.Status())
			}
			time.Sleep(time.Millisecond)
		}
		pic := v.player.Picture()
		if i := max(p.index, 0); v.player.Status().Position != p.ns || pic.PTS != p.ns || pic.Index != i || pic.Pixels == nil || int(pic.Pixels.Pix[0]) < 40*i-4 || int(pic.Pixels.Pix[0]) > 40*i+4 {
			t.Fatal("step did not present the requested VFR picture", p, v.player.Status(), pic.PTS, pic.Index)
		}
	}
	if err := v.settings(30_000_000, 400_000_000, 2, true); err != nil || !v.doc.Dirty() {
		t.Fatal("edit", err)
	}
	if err := v.insert(timeline, timeline.rev, "Film", media.Second); err == nil {
		t.Fatal("unsaved trim applied to a different timeline")
	}
	code := v.doc.Metadata.Code
	if !code.Undo() || v.doc.Dirty() {
		t.Fatal("metadata undo")
	}
	if err := v.settings(0, 400_000_000, 2, true); err == nil {
		t.Fatal("stale edit")
	}
	if !code.Redo() {
		t.Fatal("metadata redo")
	}
	if err := v.readSettings(v.player.Clip()); err != nil {
		t.Fatal(err)
	}
	if err := docs.SaveAsset(v.doc); err != nil || v.doc.Dirty() {
		t.Fatal("save", err)
	}
	if err := docs.CloseAsset(req.Asset, false); err != nil || v.player.Status().Phase != matroska.Released {
		t.Fatal("close", err, v.player.Status())
	}
	v = open()
	if v.in != 30_000_000 || v.out != 400_000_000 || v.poster != 2 || !v.loop {
		t.Fatal("reopen", v.in, v.out, v.poster, v.loop)
	}
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, b.Bytes()) {
		t.Fatal("source changed", err)
	}
	saved, err := asset.ParseSourceMeta(v.doc.Metadata.Code.Bytes(), path+".meta")
	if err != nil || saved.Settings.Int("unrelated", 0) != 42 {
		t.Fatal("unrelated setting", err)
	}
	before := bytes.Clone(timeline.doc.Source.Code.Bytes())
	if err := v.insert(timeline, timeline.rev, "Film", media.Second); err != nil {
		t.Fatal(err)
	}
	timeline.refresh()
	if v.captionAt(timeline, meta.ID, 0) != "radio.storm" || v.captionAt(timeline, meta.ID, media.Second/10) != "" {
		t.Fatal("caption out of sync")
	}
	l := timeline.track("Film")
	if l == nil || len(l.clips) != 1 {
		t.Fatal("missing video clip", timeline.issue)
	}
	c := l.clips[0]
	if c.Asset != meta.ID || c.Window.Start != media.Second || c.Window.End != media.Second*137/100 || c.Window.In != 0 {
		t.Fatal("range", c)
	}
	if err := v.insert(timeline, timeline.rev, "Film", media.Second); err == nil {
		t.Fatal("overlap accepted")
	}
	if err := timeline.doc.Binding.Undo(); err != nil || !bytes.Equal(timeline.doc.Source.Code.Bytes(), before) {
		t.Fatal("undo", err)
	}
	if err := timeline.doc.Binding.Redo(); err != nil {
		t.Fatal(err)
	}
	if err := docs.SaveAsset(timeline.doc); err != nil {
		t.Fatal(err)
	}
}

func TestCaptionSourceCursor(t *testing.T) {
	w := sequence.Window{Start: 20, End: 35, In: 7, Speed: media.Rate{Num: 1, Den: 2}}
	for _, tc := range []struct {
		at, expected media.Tick
		ok           bool
	}{{7, 20, true}, {10, 26, true}, {14, 34, true}, {6, 0, false}, {15, 0, false}} {
		if got, ok := sourceCursor(w, tc.at); ok != tc.ok || got != tc.expected {
			t.Fatal(tc, got, ok)
		}
	}
	w.Loop = 10
	if got, ok := sourceCursor(w, 0); !ok || got != 26 {
		t.Fatal("loop", got, ok)
	}
	if _, ok := sourceCursor(w, 10); ok {
		t.Fatal("loop end accepted")
	}
}
