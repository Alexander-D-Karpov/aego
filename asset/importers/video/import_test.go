package video_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"strings"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/importers/video"
	"go.akarpov.ru/aego/asset/loader"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/matroska"
	"go.akarpov.ru/aego/vfs"
	"go.akarpov.ru/aego/vfs/memfs"
	"go.akarpov.ru/aego/vfs/pakfs"
)

type countedFS struct {
	vfs.FS
	reads int
}

func (s *countedFS) Open(path string) (vfs.File, error) {
	s.reads++
	return s.FS.Open(path)
}

func videoFixture(t *testing.T) *pipeline.ImportContext {
	t.Helper()
	dst := matroska.NewBuffer(4 << 20)
	w, err := matroska.NewWriter(dst, matroska.Format{Width: 32, Height: 24, Channels: 1, Rate: 48000})
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 32, 24))
	for i := range 24 {
		for n := 0; n < len(img.Pix); n += 4 {
			img.Pix[n], img.Pix[n+1], img.Pix[n+2], img.Pix[n+3] = byte(i*10), 30, byte(255-i*10), 255
		}
		if err := w.Frame(int64(i)*matroska.Second/4, img); err != nil {
			t.Fatal(err)
		}
		pcm := make([]int16, 12000)
		pcm[0] = int16(i + 1)
		if err := w.Audio(pcm); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(6 * matroska.Second); err != nil {
		t.Fatal(err)
	}
	meta := asset.NewSourceMeta("video", 1, pipeline.Settings{"inNS": aetext.Int(500000000), "outNS": aetext.Int(5750000000), "loop": aetext.Bool(true), "poster": aetext.Int(21)})
	return &pipeline.ImportContext{ID: meta.ID, Path: "station.mkv", Source: dst.Bytes(), Meta: meta}
}

func TestPreparedVideoFromVFS(t *testing.T) {
	t.Run("development", func(t *testing.T) { checkVideoMount(t, false) })
	t.Run("release", func(t *testing.T) { checkVideoMount(t, true) })
}

func checkVideoMount(t *testing.T, packed bool) {
	c := videoFixture(t)
	before := sha256.Sum256(c.Source)
	out, err := (video.Importer{}).Import(c)
	if err != nil || out.Kind != asset.ArtVideo || len(out.Artifacts) != 4 || before != sha256.Sum256(c.Source) {
		t.Fatal("prepared video", err)
	}
	files := map[string][]byte{}
	e := asset.Entry{ID: c.ID, Kind: out.Kind}
	for i, a := range out.Artifacts {
		name := fmt.Sprint(i)
		files[name] = bytes.Clone(a.Data)
		sum := sha256.Sum256(a.Data)
		e.Artifacts = append(e.Artifacts, asset.Artifact{Kind: a.Kind, Path: "res://" + name, Size: int64(len(a.Data)), Hash: fmt.Sprintf("%x", sum[:8])})
	}
	index := asset.NewIndex()
	index.Put(e)
	index, err = asset.ReadIndex(asset.WriteIndex(index), "video")
	if err != nil {
		t.Fatal(err)
	}
	mount := vfs.Mount{Scheme: "res", Source: memfs.New(files)}
	if packed {
		var inputs []pakfs.InputFile
		for i, a := range out.Artifacts {
			entry := pakfs.InputFile{Path: fmt.Sprint(i), Kind: a.Kind, Codec: pakfs.CodecFlate, Data: a.Data}
			if a.Kind == asset.ArtVideo {
				entry.AssetID = c.ID
			}
			inputs = append(inputs, entry)
		}
		raw, err := pakfs.Build(inputs)
		if err != nil {
			t.Fatal(err)
		}
		archive, err := pakfs.OpenBytes(raw)
		if err != nil {
			t.Fatal(err)
		}
		mount.Source = archive
		for _, entry := range archive.Entries {
			if entry.Path == "3" {
				files["3"] = raw[entry.Offset : entry.Offset+entry.CompressedSize]
			}
		}
	}
	store, err := vfs.New(mount)
	if err != nil {
		t.Fatal(err)
	}
	fs := &countedFS{FS: store}
	defer store.Unmount("res")
	l := loader.New(nil, nil, nil)
	defer l.Close()
	if err := l.Mount(index, fs); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Video(ids.NewAssetID()); err == nil {
		t.Fatal("unresolved source")
	}
	source, err := l.Video(c.ID)
	if err != nil || fs.reads != 0 {
		t.Fatal(err, fs.reads)
	}
	ctx := t.Context()
	poster, err := source.Poster(ctx)
	if err != nil || fs.reads != 1 {
		t.Fatal(err, fs.reads)
	}
	thumb, err := jpeg.Decode(bytes.NewReader(poster))
	if err != nil {
		t.Fatal(err)
	}
	if r, _, b, _ := thumb.At(0, 0).RGBA(); r <= b {
		t.Fatal("wrong poster", r, b)
	}
	clip, closePages, err := source.Open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer closePages.Close()
	if fs.reads != 2 || clip.In != 500000000 || clip.Out != 5750000000 || !clip.Loop || clip.Poster != 21 || clip.Frames() != 24 {
		t.Fatal("clip", fs.reads, clip)
	}
	if _, err := clip.Decode(22); err != nil || fs.reads != 3 {
		t.Fatal("random access", err, fs.reads)
	}
	if _, err := clip.Decode(23); err != nil || fs.reads != 3 {
		t.Fatal("repeated seek", err, fs.reads)
	}
	sample := make([]int16, 1)
	if _, err := clip.ReadPCM(sample, 12000); err != nil || sample[0] != 2 || fs.reads != 4 {
		t.Fatal("sound", err, fs.reads, sample)
	}
	closePages.Close()
	if _, err := clip.ReadPCM(sample, 0); !errors.Is(err, context.Canceled) {
		t.Fatal("stale sound", err)
	}
	files["3"][0] ^= 1
	clip, closePages, err = source.Open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer closePages.Close()
	if _, err := clip.Decode(23); err == nil {
		t.Fatal("changed source accepted")
	}
}

func TestRejectInvalidMovieSettings(t *testing.T) {
	c := videoFixture(t)
	for key, value := range (pipeline.Settings{"inNS": aetext.Int(6 * matroska.Second), "outNS": aetext.Int(0), "loop": aetext.Int(1), "poster": aetext.Int(24)}) {
		prev := c.Meta.Settings[key]
		c.Meta.Settings[key] = value
		if _, err := (video.Importer{}).Import(c); err == nil {
			t.Fatal(key)
		}
		c.Meta.Settings[key] = prev
	}
	c.Source = c.Source[:54]
	if _, err := (video.Importer{}).Import(c); err == nil {
		t.Fatal("truncated source")
	}
}

func TestPageOnlyReload(t *testing.T) {
	c := videoFixture(t)
	out, err := (video.Importer{}).Import(c)
	if err != nil {
		t.Fatal(err)
	}
	e := asset.Entry{ID: c.ID, Kind: out.Kind}
	files := map[string][]byte{}
	for i, a := range out.Artifacts {
		name := fmt.Sprint(i)
		sum := sha256.Sum256(a.Data)
		files[name] = a.Data
		e.Artifacts = append(e.Artifacts, asset.Artifact{Kind: a.Kind, Path: "res://" + name, Size: int64(len(a.Data)), Hash: fmt.Sprintf("%x", sum[:8])})
	}
	index := asset.NewIndex()
	index.Put(e)
	store, err := vfs.New(vfs.Mount{Scheme: "res", Source: memfs.New(files)})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Unmount("res")
	l := loader.New(nil, nil, nil)
	defer l.Close()
	if err = l.Mount(index, store); err != nil {
		t.Fatal(err)
	}
	if err = l.Preload(c.ID); err != nil {
		t.Fatal(err)
	}
	gen := l.Generation()
	if err = l.Swap([]asset.Entry{e}, nil); err != nil || l.Generation() != gen {
		t.Fatal("unchanged reload", err)
	}
	last := len(e.Artifacts) - 1
	if e.Artifacts[last].Kind != asset.ArtVideoPage {
		t.Fatal("no movie page")
	}
	e.Artifacts = append([]asset.Artifact(nil), e.Artifacts...)
	page := bytes.Clone(files[fmt.Sprint(last)])
	page[0] ^= 1
	sum := sha256.Sum256(page)
	e.Artifacts[last].Hash = fmt.Sprintf("%x", sum[:8])
	files[fmt.Sprint(last)] = page
	if err = l.Swap([]asset.Entry{e}, nil); err != nil || l.Generation() != gen+1 {
		t.Fatal("page-only update lost", err)
	}
	if err = l.Swap([]asset.Entry{e}, nil); err != nil || l.Generation() != gen+1 {
		t.Fatal("duplicate reload", err)
	}
}

func TestInvalidVideoPackets(t *testing.T) {
	imp := video.Importer{}
	if code := pipeline.ImportErrorCode(imp); code != asset.CodeVideo {
		t.Fatal(code)
	}
	for _, name := range []string{"damaged.mkv", "unsupported.codec"} {
		t.Run(name, func(t *testing.T) {
			ctx := videoFixture(t)
			data, err := os.ReadFile("testdata/" + name)
			if err != nil {
				t.Fatal(err)
			}
			want := "invalid or truncated"
			if name == "unsupported.codec" {
				codec := bytes.TrimSpace(data)
				if len(codec) != len("V_MJPEG") {
					t.Fatal("invalid codec fixture")
				}
				ctx.Source = bytes.Replace(ctx.Source, []byte("V_MJPEG"), codec, 1)
				want = `track 1 uses "` + string(codec) + `"`
			} else {
				ctx.Source = data
			}
			if res, err := imp.Import(ctx); res != nil || err == nil || !strings.Contains(err.Error(), ctx.Path) || !strings.Contains(err.Error(), want) {
				t.Fatalf("want %q at %s, got %v", want, ctx.Path, err)
			}
		})
	}
}
