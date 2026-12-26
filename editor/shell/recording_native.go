//go:build !js

package shell

import (
	"context"
	"errors"
	"fmt"
	"image"
	"path/filepath"
	"strconv"
	"time"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/mathx"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/editor/core/capture"
	ed "go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/play"
	"go.akarpov.ru/aego/editor/core/sysopen"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/problems"
	timeline "go.akarpov.ru/aego/format/capture"
	"go.akarpov.ru/aego/format/matroska"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/render/recording"
	"go.akarpov.ru/aego/render/rt"
	"go.akarpov.ru/aego/render/view"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

type gameRecording struct {
	problem                        string
	problemRev                     uint64
	unregister                     func()
	readback                       time.Duration
	app                            *App
	expanded, hud, captions, sound bool
	still, request                 bool
	choice, size, fps, limit       int
	directory, path, saved         string
	viewID                         view.ID
	world                          *engine.World
	epoch                          time.Time
	live                           *recording.Live
	target                         *rt.Target
	area                           image.Rectangle
	buf                            []byte
	shot                           chan error
}

func (a *App) setupRecording() {
	a.recording = &gameRecording{app: a, hud: true, captions: true, sound: true}
	a.gameView.Recording = a.recording
	a.recording.watchFailures(a.ctx.Problems)
	a.ctx.Profiler = append(a.ctx.Profiler, ed.ProfilerSection{Title: i18n.T("editor.record.profile", "Game recording"), Play: true, Draw: func() {
		r := a.recording
		ui := a.ctx.UI
		if r == nil || r.live == nil {
			widgets.LabelDim(ui, i18n.Tr("editor.record.off", "Not recording"))
			return
		}
		st := r.live.Status()
		widgets.Label(ui, i18n.Tr("editor.record.performance", "Readback {read} ms, JPEG {encode} ms", i18n.Float("read", float64(r.readback)/1e6, 2), i18n.Float("encode", float64(st.LastEncode)/1e6, 2)))
		widgets.LabelDim(ui, i18n.Tr("editor.record.pressure", "Queued {count}, peak {peak}, dropped {lost}", i18n.Int("count", int64(st.Queued)), i18n.Int("peak", int64(st.Peak)), i18n.Int("lost", st.Dropped)))
		widgets.LabelDim(ui, i18n.Tr("editor.record.disk", "Written {bytes} B, readback buffer {memory} B", i18n.Int("bytes", st.Bytes), i18n.Int("memory", int64(cap(r.buf)))))
	}})
}

func (a *App) closeRecording() {
	if r := a.recording; r != nil {
		if r.live != nil {
			r.live.Cancel()
			<-r.live.Done()
		}
		if r.shot != nil {
			<-r.shot
		}
		if r.unregister != nil {
			r.unregister()
		}
		r.app = nil
		a.recording = nil
	}
}

func (r *gameRecording) watchFailures(s *problems.Service) {
	if s == nil {
		return
	}
	r.unregister = s.Add(problems.Source{
		Revision: func() uint64 { return r.problemRev },
		Append: func(dst []problems.Diagnostic) []problems.Diagnostic {
			if r.problem == "" {
				return dst
			}
			return append(dst, problems.Diagnostic{
				Owner: "recording", Code: asset.CodeRecording, Severity: problems.Error,
				Message: r.problem,
				Help:    i18n.Tr("editor.record.fix", "Check the destination folder, available space and active camera before trying again."),
			})
		},
	})
}
func (r *gameRecording) trouble(err error) {
	if err == nil || errors.Is(err, context.Canceled) {
		return
	}
	msg := err.Error()
	if msg == r.problem {
		return
	}
	r.problem = msg
	r.problemRev++
	r.app.ctx.Notify(ed.LevelError, asset.CodeRecording+" · "+msg)
}

func (r *gameRecording) Layers() (bool, bool, bool) {
	active := r.request
	if r.live != nil {
		st := r.live.Status()
		active = !st.Paused && !st.Stopping && !st.Done
	}
	return r.hud, r.captions, active
}

func (r *gameRecording) Frame(t *rt.Target, views []view.View) {
	r.target = t
	if t == nil {
		return
	}
	r.area = image.Rect(0, 0, t.W, t.H)
	if r.viewID != (view.ID{}) {
		for _, v := range views {
			if v.ID == r.viewID {
				b := v.Viewport
				r.area = r.area.Intersect(image.Rect(int(b.X+.5), int(b.Y+.5), int(b.X+b.W+.5), int(b.Y+b.H+.5)))
				return
			}
		}
		r.area = image.Rectangle{}
	}
}

func (r *gameRecording) read(dst *image.RGBA) error {
	t, a := r.target, r.area
	if t == nil || a.Empty() || a.Dx() > 8192 || a.Dy() > 8192 || int64(a.Dx())*int64(a.Dy()) > 16<<20 {
		return timeline.ErrFormat
	}
	n := a.Dx() * a.Dy() * 4
	if cap(r.buf) < n {
		r.buf = make([]byte, n)
	}
	p := r.buf[:n]
	start := time.Now()
	if err := r.app.ctx.Engine.GPU().ReadPixels(t.Texture, a.Min.X, a.Min.Y, a.Dx(), a.Dy(), p); err != nil {
		return err
	}
	r.readback = time.Since(start)
	recording.Fit(dst, p, a.Dx(), a.Dy(), false)
	return nil
}

func (r *gameRecording) begin() error {
	r.request = false
	w, h := r.area.Dx(), r.area.Dy()
	switch r.size {
	case 1:
		w, h = 1280, 720
	case 2:
		w, h = 1920, 1080
	}
	if w < 1 || h < 1 || w > 4096 || h > 4096 {
		return timeline.ErrFormat
	}
	dir := r.directory
	if dir == "" {
		var err error
		dir, err = capture.Prepare(r.app.opt.Project.Root)
		if err != nil {
			return err
		}
	}
	r.epoch = time.Now()
	name := filepath.Join(dir, "game-"+r.epoch.Format("20060102-150405.000000000"))
	if r.still {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		if err := r.read(img); err != nil {
			return err
		}
		r.path = name + ".png"
		r.shot = make(chan error, 1)
		go func(path string, done chan error) { done <- recording.SavePNG(context.Background(), path, img) }(r.path, r.shot)
		r.buf = nil
		return nil
	}
	cfg := timeline.Config{Format: matroska.Format{Width: w, Height: h}, FPS: media.Rate{Num: []uint32{30, 60, 24}[r.fps], Den: 1}, Out: media.Second * []media.Tick{60, 300, 900}[r.limit]}
	var sound recording.AudioFeed
	if r.sound {
		cfg.Format.Rate, cfg.Format.Channels = 48000, 2
		if m := audio.ModuleOf(r.app.ctx.Engine); m != nil && m.Mixer() != nil {
			tap, err := m.Mixer().TapOutput(65536)
			if err != nil {
				return err
			}
			sound = tap
			cfg.Format.Rate = tap.SampleRate()
		}
	}
	r.path = name + ".mkv"
	live, err := recording.StartFile(context.Background(), r.path, cfg, sound, 0)
	if err != nil {
		if sound != nil {
			sound.Stop()
		}
		return err
	}
	r.live = live
	return nil
}

func (a *App) finishRecordingFrame() {
	r := a.recording
	if r == nil {
		return
	}
	r.finish()
	r.target = nil
}

func (r *gameRecording) complete(err error) {
	if err == nil {
		r.saved = r.path
		r.app.ctx.Notify(ed.LevelInfo, i18n.Note("editor.shell.saved_rel", "Saved {rel}", i18n.Str("rel", r.path)))
	} else {
		r.trouble(err)
	}
	r.buf = nil
}

func (r *gameRecording) finish() {
	if r.shot != nil {
		select {
		case err := <-r.shot:
			r.shot = nil
			r.complete(err)
		default:
		}
		return
	}
	if r.live != nil {
		if st := r.live.Status(); st.Done {
			r.live = nil
			r.complete(st.Err)
			return
		} else if st.Stopping {
			return
		}
	}
	if r.live == nil && !r.request {
		return
	}
	if r.app.play.State() == play.Stopped || r.world != r.app.play.World() {
		r.request = false
		if r.live != nil {
			r.trouble(r.live.Stop(time.Since(r.epoch)))
		}
		return
	}
	if r.live != nil && r.live.Status().Paused {
		r.trouble(r.live.Pause(time.Since(r.epoch), true))
		return
	}
	if r.target == nil || r.area.Empty() {
		r.request = false
		if r.live != nil {
			r.trouble(r.live.Stop(time.Since(r.epoch)))
		}
		r.trouble(errors.New(i18n.Tr("editor.record.unavailable", "Recording stopped because the selected game output is no longer visible.")))
		return
	}
	now := time.Since(r.epoch)
	if r.request {
		if err := r.begin(); err != nil {
			r.trouble(err)
			return
		}
		now = 0
	}
	if r.live != nil {
		if err := r.live.Capture(now, r.read); err != nil && !errors.Is(err, recording.ErrStopped) {
			r.trouble(err)
		}
	}
}

func recordingLabel(st recording.Status) string {
	if st.Stopping {
		return i18n.Tr("editor.record.saving", "Saving…")
	}
	if st.Paused {
		return i18n.Tr("editor.record.paused", "Paused")
	}
	return "REC"
}

// Indicator belongs to the editor layer and never takes focus from the game.
func (r *gameRecording) Indicator(ui *core.Context, area mathx.Rect) {
	if r.live == nil || area.W < 48 || area.H < ui.Theme.BarHeight+12 {
		return
	}
	st := r.live.Status()
	seconds := int(st.Duration.Seconds())
	label := fmt.Sprintf("%s %02d:%02d", recordingLabel(st), seconds/60, seconds%60)
	h := ui.Theme.BarHeight
	w := min(area.W-12, ui.TextSize(label).X+h+10)
	box := mathx.Rect{X: area.X + area.W - w - 6, Y: area.Y + 6, W: w, H: h}
	ui.Rect(box, ui.Theme.BarBg)
	ui.Outline(box, ui.Theme.BarBorder)
	icon, tint := "anim.record", ui.Theme.Error
	if st.Paused || st.Stopping {
		icon, tint = "play.pause", ui.Theme.TextDim
		if st.Stopping {
			icon = "view.save_take"
		}
	}
	widgets.IconAt(ui, mathx.Rect{X: box.X + (h-16)/2, Y: box.Y + (h-16)/2, W: 16, H: 16}, icon, tint)
	box.X += h
	box.W -= h + 4
	ui.TextIn(box, widgets.Elide(ui, label, box.W), ui.Theme.Text, core.AlignCenter)
}

func (r *gameRecording) Draw(ui *core.Context, area mathx.Rect) mathx.Rect {
	th := &ui.Theme
	h := th.BarHeight
	live := r.live != nil
	busy := live || r.shot != nil || r.request
	rows := 1
	w := h + 6
	if r.expanded {
		w = 328
		rows = 3
		if !busy {
			rows = 5
		}
	}
	bounds := mathx.Rect{X: area.X + 6, Y: area.Y + h + 10, W: min(w, area.W-12), H: float32(rows) * h}
	if !r.expanded && !live && area.W > 520 {
		bounds.X = area.X + area.W - 6 - bounds.W
		bounds.Y = area.Y + 6
	}
	if !r.expanded && live {
		region := area
		region.X, region.Y = bounds.X+w, bounds.Y-6
		region.W -= region.X - area.X
		region.H -= region.Y - area.Y
		r.Indicator(ui, region)
	}
	ui.PushClip(bounds)
	defer ui.PopClip()
	row := bounds
	row.H = h
	bar := widgets.BeginToolbar(ui, row)
	ui.Outline(row, th.BarBorder)
	if bar.Button(ui.ID("recording-panel"), "view.recording", i18n.Tr("editor.record.title", "Game recording"), r.expanded, true) {
		r.expanded = !r.expanded
		return bounds
	}
	if !r.expanded {
		return bounds
	}
	if !busy {
		if bar.Button(ui.ID("take-shot"), "view.capture", i18n.Tr("editor.record.still", "Save a PNG of the selected game output"), false, true) {
			r.arm(true)
		}
		if bar.TintButton(ui.ID("record-game"), "anim.record", i18n.Tr("editor.record.start", "Record a Matroska movie"), false, true, th.Error) {
			r.arm(false)
		}
		bar.Separator()
		if bar.Button(ui.ID("record-folder"), "file.folder", i18n.Tr("editor.record.folder", "Choose the folder for new captures"), false, true) {
			picker := sysopen.Picker(r.app.ctx.Engine.Window(), platform.DialogFolder, "", "")
			if picker == nil {
				r.trouble(errors.New(i18n.Tr("editor.record.no_picker", "Folder selection is unavailable on this platform.")))
			} else {
				start := r.directory
				if start == "" {
					start = r.app.opt.Project.Root
				}
				picker(start, func(path string) {
					if r.app != nil {
						r.directory = path
					}
				})
			}
		}
		if bar.Button(ui.ID("record-open"), "file.open", i18n.Tr("editor.record.open", "Open the last saved capture"), false, r.saved != "") {
			r.trouble(sysopen.Open(r.saved))
		}
		title := i18n.Tr("editor.record.title", "Game recording")
		label := mathx.Rect{X: bar.X(), Y: row.Y, W: row.X + row.W - bar.X(), H: h}
		ui.TextIn(label, widgets.Elide(ui, title, label.W), th.Text, core.AlignCenter)
		r.options(ui, row)
	} else if live {
		st := r.live.Status()
		if !st.Stopping {
			icon, tip := "play.pause", i18n.Tr("editor.record.pause", "Pause both tracks while the game continues")
			if st.Paused {
				icon, tip = "play.start", i18n.Tr("editor.record.resume", "Resume recording")
			}
			if bar.Button(ui.ID("pause-capture"), icon, tip, st.Paused, true) {
				r.trouble(r.live.Pause(time.Since(r.epoch), !st.Paused))
			}
			if bar.Button(ui.ID("save-capture"), "view.save_take", i18n.Tr("editor.record.stop", "Stop and save the recording"), false, true) {
				r.trouble(r.live.Stop(time.Since(r.epoch)))
			}
		}
		if bar.Button(ui.ID("cancel-capture"), "ui.close", i18n.Tr("editor.record.cancel", "Discard the recording"), false, true) {
			r.live.Cancel()
		}
		status := recordingLabel(st)
		ui.TextIn(mathx.Rect{X: bar.X(), Y: row.Y, W: row.X + row.W - bar.X(), H: h}, fmt.Sprintf("%s  %.1f s   %.1f MiB", status, st.Duration.Seconds(), float64(st.Bytes)/(1<<20)), th.Text, core.AlignCenter)
		row.Y += h
		ui.Rect(row, th.BarBg)
		ui.TextIn(row, i18n.Note("editor.record.counts", "{frames} frames · {lost} dropped · queue {queue}", i18n.Str("frames", strconv.FormatInt(st.Frames, 10)), i18n.Str("lost", strconv.FormatInt(st.Dropped, 10)), i18n.Str("queue", strconv.Itoa(st.Queued))), th.Text, core.AlignCenter)
		row.Y += h
		ui.Rect(row, th.BarBg)
		ui.TextIn(row, widgets.Elide(ui, filepath.Base(r.path), row.W-8), th.TextDim, core.AlignCenter)
	} else {
		ui.TextIn(bounds, i18n.Tr("editor.record.saving", "Saving…"), th.Text, core.AlignCenter)
	}
	ui.Outline(bounds, th.BarBorder)
	return bounds
}

func (r *gameRecording) arm(still bool) {
	views := r.app.play.Views()
	r.viewID = view.ID{}
	if r.choice > 0 {
		if r.choice > len(views) {
			return
		}
		r.viewID = views[r.choice-1].ID
	}
	r.problem = ""
	r.problemRev++
	r.still, r.request, r.world = still, true, r.app.play.World()
}

func (r *gameRecording) options(ui *core.Context, row mathx.Rect) {
	views := r.app.play.Views()
	if r.choice > len(views) {
		r.choice = 0
	}
	row.Y += row.H
	bar := widgets.BeginToolbar(ui, row)
	source := i18n.Tr("editor.record.whole", "All views")
	if r.choice > 0 {
		source = i18n.Note("editor.record.view", "View {n}", i18n.Str("n", strconv.Itoa(r.choice)))
	}
	if ok, _ := bar.TextButton(ui.ID("record-output"), source, i18n.Tr("editor.record.next", "Cycle through camera viewports")); ok {
		r.choice = (r.choice + 1) % (1 + len(views))
	}
	if ok, _ := bar.TextButton(ui.ID("record-size"), []string{i18n.Tr("editor.record.actual", "Original size"), "1280 × 720", "1920 × 1080"}[r.size], i18n.Tr("editor.record.size", "Cycle output sizes. Resizing the view adds bars to preserve the aspect ratio.")); ok {
		r.size = (r.size + 1) % 3
	}
	row.Y += row.H
	bar = widgets.BeginToolbar(ui, row)
	if ok, _ := bar.TextButton(ui.ID("record-fps"), []string{"30 FPS", "60 FPS", "24 FPS"}[r.fps], i18n.Tr("editor.record.fps", "Change the picture rate")); ok {
		r.fps = (r.fps + 1) % 3
	}
	if ok, _ := bar.TextButton(ui.ID("record-duration"), []string{"01:00", "05:00", "15:00"}[r.limit], i18n.Tr("editor.record.limit", "Change the recording limit in minutes and seconds")); ok {
		r.limit = (r.limit + 1) % 3
	}
	bar.Separator()
	ui.TextIn(mathx.Rect{X: bar.X(), Y: row.Y, W: row.X + row.W - bar.X(), H: row.H}, "MKV · JPEG / PCM", ui.Theme.TextDim, core.AlignCenter)
	row.Y += row.H
	bar = widgets.BeginToolbar(ui, row)
	toggle := func(label string, value *bool) {
		bar.Label = ui.Theme.TextDim
		prefix := "− "
		if *value {
			bar.Label = ui.Theme.Text
			prefix = "+ "
		}
		if ok, _ := bar.TextButton(ui.ID(label), prefix+label, label); ok {
			*value = !*value
		}
	}
	toggle("HUD", &r.hud)
	toggle(i18n.Tr("editor.record.captions", "Captions"), &r.captions)
	toggle(i18n.Tr("editor.record.audio", "Audio"), &r.sound)
	row.Y += row.H
	ui.Rect(row, ui.Theme.BarBg)
	path := r.directory
	if path == "" {
		path = capture.Dir
	}
	ui.TextIn(row, widgets.Elide(ui, path, row.W-8), ui.Theme.TextDim, core.AlignCenter)
}
