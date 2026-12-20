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

	"aego/asset"
	media "aego/core/mediatime"
	"aego/editor/core/document"
	"aego/format/aetext"
	"aego/format/matroska"
)

type moviePreview struct {
	movie *matroska.Movie
	jpeg  []byte
}

func (m moviePreview) Poster(context.Context) ([]byte, error) { return m.jpeg, nil }
func (m moviePreview) Open(context.Context) (*matroska.Clip, io.Closer, error) {
	return &matroska.Clip{Movie: m.movie, Out: m.movie.Duration()}, nil, nil
}

func TestVideoDocumentHistoryAndInsert(t *testing.T) {
	timeline := openTimeline(t, `sequence version=1 {
 duration=705600000 fps=30
 role id="Panel" {kind="screen"}
 track id="Film" {kind="video" role="Panel" property="Feed"}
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
	v.step(3)
	v.step(1)
	if v.player.Status().Position != 30_000_000 {
		t.Fatal("previous frame did not use PTS")
	}
	if err := v.settings(30_000_000, 400_000_000, 2, true); err != nil || !v.doc.Dirty() {
		t.Fatal("edit", err)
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
