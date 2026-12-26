package editor

import (
	"context"
	"errors"
	"io"
	"math"
	"time"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/contracts/cinematic"
	"go.akarpov.ru/aego/contracts/voiceover"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	media "go.akarpov.ru/aego/core/mediatime"
	editorctx "go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/editor/ext"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/matroska"
	"go.akarpov.ru/aego/format/sequence"
	"go.akarpov.ru/aego/modules/narrative"
	"go.akarpov.ru/aego/render/texture"
)

const videoHandler = narrative.ID + ".video"

func registerVideo(r *ext.Registry) error {
	ed := r.Editor()
	r.Tick(func() {
		if ed == nil || ed.Docs == nil {
			return
		}
		for _, d := range ed.Docs.AssetDocuments() {
			v, ok := d.View.(*videoView)
			if !ok {
				continue
			}
			id := "asset.document/" + d.Asset.String()
			if maxID := r.MaximizedPanel(); ed.Docs.InPlay() || !r.PanelVisible(id) || maxID != "" && maxID != id {
				v.close()
			}
		}
	})
	return r.DocumentHandler(document.Handler{
		ID: videoHandler, Name: i18n.T("editor.video.title", "Video viewer"), Icon: "file.video", Kinds: []asset.ArtifactKind{asset.ArtVideo}, Extensions: []string{".mkv"},
		Capabilities: document.View | document.Preview | document.EditMetadata | document.RevealSource,
		Open: r.DocumentView(func(d *document.AssetDocument) func(*services.Frame, mathx.Rect) {
			if v, ok := d.View.(*videoView); ok {
				return v.draw
			}
			v := &videoView{ed: ed, doc: d}
			d.View = v
			d.Binding.Close = v.close
			return v.draw
		}),
	})
}

// The viewer can inspect the whole source, including frames outside the saved playback window.
type untrimmed struct{ asset.VideoSource }

func (s untrimmed) Open(ctx context.Context) (*matroska.Clip, io.Closer, error) {
	c, closer, err := s.VideoSource.Open(ctx)
	if err != nil {
		return nil, closer, err
	}
	return &matroska.Clip{Movie: c.Movie, Out: c.Duration(), Poster: c.Poster}, closer, nil
}

type videoMixer interface {
	PreviewVideo(ids.AssetID, cinematic.AudioTrack) error
	PreviewEpoch() uint64
	PreviewPosition() (float32, bool)
	StopPreview() error
}

type videoView struct {
	ed                            *editorctx.Editor
	doc                           *document.AssetDocument
	player                        matroska.Player
	tex                           texture.FrameTexture
	strip                         movieStrip
	lines                         lineSheet
	locale                        string
	captionSamples                []sequence.Sample
	anchor                        int64
	sound                         videoMixer
	epoch                         uint64
	source                        previewSource
	metaRev                       uint64
	bytes                         int64
	in, out                       int64
	poster                        int
	last                          float64
	started, playing, loop, muted bool
	summary                       string
	issue, editErr                error
}

func (v *videoView) close() {
	v.pause()
	v.player.Close()
	v.source = previewSource{}
	v.tex.Close()
	v.strip.close()
	v.lines = lineSheet{}
	v.captionSamples = nil
	v.started = false
	v.summary = ""
}

func (v *videoView) pause() {
	v.playing = false
	v.player.Pause()
	if v.sound != nil && v.sound.PreviewEpoch() == v.epoch {
		if err := v.sound.StopPreview(); err != nil {
			v.editErr = err
			return
		}
	}
	v.sound = nil
}

func (v *videoView) refresh() {
	if v.ed.Loader == nil {
		if v.started {
			v.close()
		}
		return
	}
	if !v.started || !v.source.current(v.ed.Loader) {
		v.close()
		v.started = true
		v.source = trackPreview(v.ed.Loader, v.doc.Asset, asset.ArtVideo)
		v.out = 0
		v.editErr = nil
		src, err := v.ed.Loader.Video(v.doc.Asset)
		if err == nil {
			v.bytes = src.Size()
			v.strip.source = src
			err = v.player.Prepare(context.Background(), untrimmed{src}, 15*time.Second)
		}
		v.issue = err
	}
	if v.issue != nil {
		return
	}
	st := v.player.Poll()
	if st.Err != nil {
		v.issue = st.Err
		v.pause()
		return
	}
	if c := v.player.Clip(); c != nil {
		if v.out == 0 || v.doc.Metadata != nil && v.doc.Metadata.Code != nil && v.metaRev != v.doc.Metadata.Code.Rev() {
			v.pause()
			v.editErr = v.readSettings(c)
		}
	}
}

func (v *videoView) readSettings(c *matroska.Clip) error {
	v.in, v.out, v.loop, v.poster = 0, c.Duration(), false, c.Poster
	d := v.doc.Metadata
	if d == nil || d.Code == nil {
		return nil
	}
	v.metaRev = d.Code.Rev()
	meta, err := asset.ParseSourceMeta(d.Code.Bytes(), d.Path)
	if err != nil {
		return err
	}
	if meta.ID != v.doc.Asset {
		return errors.New(i18n.Tr("editor.video.changed", "The video metadata belongs to another asset."))
	}
	s := meta.Settings
	next := *c
	next.In = s["inNS"].Int
	if x, ok := s["outNS"]; ok {
		next.Out = x.Int
	}
	next.Poster = s.Int("poster", 0)
	next.Loop = s.Bool("loop", false)
	if err := next.Validate(); err != nil {
		return err
	}
	v.in, v.out, v.loop, v.poster = next.In, next.Out, next.Loop, next.Poster
	return nil
}

func (v *videoView) settings(in, out int64, poster int, loop bool) error {
	d := v.doc.Metadata
	c := v.player.Clip()
	if d == nil || d.Code == nil || d.ReadOnly || d.Conflict || d.Code.VolatileDirty() || d.Code.Rev() != v.metaRev || c == nil || v.ed.Docs == nil || v.ed.Docs.InPlay() || v.ed.Docs.AssetDocument(v.doc.Asset) != v.doc {
		return errors.New(i18n.Tr("editor.video.stale", "Resolve pending metadata changes before editing the selection."))
	}
	if in < 0 || out <= in || out > c.Duration() || poster < 0 || poster >= c.Frames() {
		return errors.New(i18n.Tr("editor.video.range", "Select at least one frame between In and Out."))
	}
	if in == v.in && out == v.out && poster == v.poster && loop == v.loop {
		return nil
	}
	meta, err := asset.ParseSourceMeta(d.Code.Bytes(), d.Path)
	if err != nil {
		return err
	}
	if meta.ID != v.doc.Asset {
		return errors.New(i18n.Tr("editor.video.changed", "The video metadata belongs to another asset."))
	}
	s := meta.Settings.Clone()
	s["inNS"], s["outNS"], s["poster"], s["loop"] = aetext.Int(in), aetext.Int(out), aetext.Int(int64(poster)), aetext.Bool(loop)
	meta.Settings = s
	v.pause()
	d.Code.ReplaceSnapshot(asset.MarshalSourceMeta(meta), false)
	return v.readSettings(c)
}

func (v *videoView) play(now float64) {
	c := v.player.Clip()
	if c == nil {
		return
	}
	at := v.player.Status().Position
	if at < v.in || at >= v.out {
		at = v.in
		v.player.SeekNS(at)
	}
	v.last = now
	v.playing = v.player.Play()
	f := c.Format()
	if v.muted || f.Channels == 0 || v.ed.Engine == nil {
		return
	}
	mx, ok := engine.Service[videoMixer](v.ed.Engine, voiceover.PreviewID)
	if !ok {
		return
	}
	start, _ := media.Rescale(at, int64(f.Rate), matroska.Second)
	end, _ := media.Rescale(v.out, int64(f.Rate), matroska.Second)
	t := cinematic.AudioTrack{Reader: c.Movie, Rate: f.Rate, Channels: f.Channels, Start: start, End: min(c.Samples(), end), Gain: .65}
	if err := mx.PreviewVideo(v.doc.Asset, t); err != nil {
		v.editErr = err
		return
	}
	v.sound, v.epoch, v.anchor = mx, mx.PreviewEpoch(), at
}

func (v *videoView) advance(now float64) {
	if !v.playing {
		if v.sound != nil {
			v.pause()
		}
		return
	}
	if v.sound != nil && v.sound.PreviewEpoch() != v.epoch {
		v.pause()
		return
	}
	dt := int64(math.Round(max(0, now-v.last) * matroska.Second))
	v.last = now
	at := v.player.Status().Position
	if v.sound != nil {
		if elapsed, live := v.sound.PreviewPosition(); live && elapsed >= 0 && elapsed <= 86400 {
			dt = max(0, v.anchor+int64(math.Round(float64(elapsed)*matroska.Second))-at)
		}
	}
	if at+dt >= v.out {
		v.pause()
		if v.loop {
			v.player.SeekNS(v.in)
			v.play(now)
		} else {
			v.player.SeekNS(v.out - 1)
		}
		return
	}
	v.player.Advance(dt)
}

func (v *videoView) step(index int) {
	if c := v.player.Clip(); c != nil {
		v.pause()
		v.player.SeekNS(c.PTS(min(c.Frames()-1, max(0, index))))
	}
}

func (v *videoView) insert(t *timeline, rev uint64, laneID string, at media.Tick) error {
	if v.doc.Dirty() || v.doc.Metadata == nil || v.doc.Metadata.Code == nil || v.doc.Metadata.Conflict || v.doc.Metadata.Code.Rev() != v.metaRev {
		return errors.New(i18n.Tr("editor.video.save_first", "Save the video selection before inserting it."))
	}
	// The player applies the asset's In point, so the sequence starts at clip-relative zero.
	duration, err := media.Rescale(v.out-v.in, int64(media.Second), matroska.Second)
	if err != nil || duration < 1 || t.program == nil || at < 0 || media.Tick(duration) > t.program.Duration()-at {
		return sequence.ErrWindow
	}
	return t.write(rev, func(n *aetext.Node) error {
		track := findTimelineNode(n, laneID)
		if track == nil || track.Head != "track" || stringValue(track, "kind") != "video" {
			return sequence.ErrWindow
		}
		if err := requireEditable(track); err != nil {
			return err
		}
		clip := &aetext.Node{Head: "clip", Attrs: identity("Video_" + fresh()[:8])}
		sequence.WriteWindow(clip, sequence.Window{Start: at, End: at + media.Tick(duration), Speed: media.Rate{Num: 1, Den: 1}})
		clip.SetField("asset", aetext.AssetRef(v.doc.Asset.String()))
		track.Blocks = append(track.Blocks, clip)
		_, err := sequence.Parse(aetext.Write(n), t.doc.Path)
		return err
	})
}

func (v *videoView) insertDialog() {
	type destination struct {
		t    *timeline
		rev  uint64
		lane string
		at   media.Tick
	}
	var choices []string
	var targets []destination
	for _, d := range v.ed.Docs.AssetDocuments() {
		t, ok := d.View.(*timeline)
		if !ok || d.Source == nil {
			continue
		}
		t.refresh()
		if t.issue != nil {
			continue
		}
		for _, l := range t.tracks {
			if stringValue(l.node, "kind") != "video" || enabled(l.node, "locked") {
				continue
			}
			choices = append(choices, d.Path+" · "+attr(l.node))
			targets = append(targets, destination{t, t.rev, attr(l.node), t.cursor})
		}
	}
	if len(choices) == 0 {
		v.editErr = errors.New(i18n.Tr("editor.video.need_track", "Open a sequence and add an unlocked video track. Use the image element name as its property."))
		return
	}
	rev := v.metaRev
	var q sequenceForm
	q.Title = i18n.Tr("editor.video.insert", "Insert at playhead")
	q.add(i18n.Tr("editor.video.track", "Video track"), choices[0], choices...)
	q.Buttons = applyButtons()
	q.Submit = func(values []string) {
		if len(values) != 1 || v.ed.Docs == nil || v.ed.Docs.AssetDocument(v.doc.Asset) != v.doc || v.metaRev != rev || v.doc.Metadata == nil || v.doc.Metadata.Code == nil || v.doc.Metadata.Code.Rev() != rev {
			return
		}
		for i, name := range choices {
			if name == values[0] {
				d := targets[i]
				v.editErr = v.insert(d.t, d.rev, d.lane, d.at)
				if v.editErr == nil {
					_, v.editErr = v.ed.OpenAsset(d.t.doc.Asset)
				}
				return
			}
		}
	}
	v.ed.Ask(q.Question)
}
