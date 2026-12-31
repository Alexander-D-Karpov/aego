//go:build aego_gltest && linux && cgo && !aego_nonative

package edit

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"go.akarpov.ru/aego/asset/audiosidecar"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/assetops"
	"go.akarpov.ru/aego/editor/core/dataedit"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/workspace"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/modules/audio/core/codec/wav"
	"go.akarpov.ru/aego/modules/audio/core/mix"
	"go.akarpov.ru/aego/platform/sdl"
)

// Exercise the real document factory and workspace with synthetic PCM and dummy audio.
func TestAudioDocumentWaveNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	t.Setenv("SDL_AUDIODRIVER", "dummy")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	bundle := i18n.Default()
	oldLanguage := bundle.Language()
	defer bundle.SetLanguage(oldLanguage)
	bundle.SetLanguage(i18n.English)
	p := newProject(t)
	s, err := Open(p, Config{Hidden: true, NoWatch: true, Width: 1280, Height: 900, Logger: log.Nop()})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	interopStep(t, s)
	ed, ws := s.App.Context(), s.App.Workspace()
	if !ws.Switch(workspace.Audio) {
		t.Fatal("Audio workspace is unavailable")
	}
	pcm := make([]float32, 48000*2)
	for frame := range 48000 {
		pcm[frame*2] = .6 * float32(math.Sin(float64(frame)*.03))
		pcm[frame*2+1] = .2 * float32(math.Sin(float64(frame)*.05))
	}
	source := wav.Encode(pcm, 48000, 2, wav.EncodeOptions{Float: true})
	const name = "assets/generated-audio.wav"
	id, err := assetops.CreateFile(ed, name, source)
	if err != nil {
		t.Fatal("create and import synthetic audio", err)
	}
	metadata, err := s.Pipeline.SourceBytes(name + ".meta")
	if err != nil {
		t.Fatal(err)
	}
	art, ok := s.Pipeline.PrimaryArtifact(id)
	if !ok {
		t.Fatal("missing imported audio artifact")
	}
	artifact, err := s.Pipeline.Artifacts().ReadFile(art.Path)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := ed.OpenAsset(id)
	if err != nil || doc == nil || doc.Handler != "audio.clip" || doc.Source != nil || doc.Metadata == nil ||
		!doc.Capabilities.Has(document.EditMetadata) || doc.Dirty() {
		t.Fatal("audio did not open as a clean shared document", err)
	}
	panelID := "asset.document/" + id.String()
	if !ws.Visible(panelID) || !ws.ToggleMaximize(panelID) {
		t.Fatal("audio document did not open or maximize")
	}
	findText := func(text string) (mathx.Rect, bool) {
		t.Helper()
		panel, ok := ws.Tree.PanelRect(panelID)
		if !ok {
			return mathx.Rect{}, false
		}
		ui := ed.UI
		for _, item := range s.App.UIList().TestDrawnItems(mathx.Rect{W: ui.Size().X, H: ui.Size().Y}, ui.Font(), text, 0, 0) {
			if item.Text == text && panel.Contains(item.Bounds.Center()) && item.Bounds.X >= item.Clip.X &&
				item.Bounds.X+item.Bounds.W <= item.Clip.X+item.Clip.W+.01 && item.Bounds.Y >= item.Clip.Y &&
				item.Bounds.Y+item.Bounds.H <= item.Clip.Y+item.Clip.H+.01 {
				return item.Bounds, true
			}
		}
		return mathx.Rect{}, false
	}
	deadline := time.Now().Add(12 * time.Second)
	var left, right mathx.Rect
	for time.Now().Before(deadline) {
		interopStep(t, s)
		var hasLeft, hasRight bool
		left, hasLeft = findText("L")
		right, hasRight = findText("R")
		if hasLeft && hasRight {
			break
		}
	}
	if right.Y-left.Y < 100 {
		t.Fatalf("central stereo waveform did not use its available height: L=%+v R=%+v", left, right)
	}
	visible := func() string {
		for _, item := range s.App.UIList().TestDrawnItems(mathx.Rect{W: ed.UI.Size().X, H: ed.UI.Size().Y}, ed.UI.Font(), "Visible:", 0, 0) {
			if strings.HasPrefix(item.Text, "Visible:") {
				return item.Text
			}
		}
		return ""
	}
	beforeVisible := visible()
	plus, ok := findText("+")
	if !ok || beforeVisible == "" {
		t.Fatal("wave navigation controls are unavailable")
	}
	interopClick(t, s, plus.Center().X, plus.Center().Y)
	interopStep(t, s)
	zoomed := visible()
	if zoomed == "" || zoomed == beforeVisible {
		t.Fatal("zoom did not change the visible frame range")
	}
	// The navigator spans the full 900-pixel waveform below the button row in this maximized layout.
	leftButton, ok := findText("<")
	if !ok {
		t.Fatal("wave navigation buttons are unavailable")
	}
	x := leftButton.Center().X - 14 + 900*.9
	y := leftButton.Center().Y + ed.UI.Theme.RowHeight/2 + ed.UI.Theme.Spacing + 8
	interopClick(t, s, x, y)
	interopStep(t, s)
	if got := visible(); got == "" || got == zoomed {
		t.Fatalf("navigator did not move the visible range: %q", got)
	}
	mod := audio.ModuleOf(s.Engine)
	if mod == nil || mod.Mixer() == nil {
		t.Fatal("audio preview module is unavailable")
	}
	game := mod.Play(&mix.Memory{PCM: make([]float32, 48000), Rate: 48000, Channels: 1}, "sfx", audio.PlayOptions{Loop: true})
	if !game.Valid() || mod.Preview(ed.Loader, id, true) != nil || mod.SetPreviewPaused(true) != nil {
		t.Fatal("could not prepare a paused preview and game voice")
	}
	interopStep(t, s)
	visibleRect, ok := findText(visible())
	if !ok {
		t.Fatal("visible-range label is unavailable")
	}
	// The ruler is the row immediately after the visible-range label.
	rulerX := leftButton.Center().X - 14 + 900*.5
	rulerY := visibleRect.Center().Y + ed.UI.Theme.RowHeight + ed.UI.Theme.Spacing
	interopClick(t, s, rulerX, rulerY)
	seekDeadline := time.Now().Add(5 * time.Second)
	var position float32
	var live bool
	for time.Now().Before(seekDeadline) {
		interopStep(t, s)
		position, live = mod.PreviewPosition()
		if live && position > .72 && position < .78 {
			break
		}
	}
	if !live || position <= .72 || position >= .78 || !mod.PreviewPaused() || !mod.Mixer().Live(game) {
		t.Fatalf("ruler did not seek only the paused preview: position=%v live=%v paused=%v game=%v",
			position, live, mod.PreviewPaused(), mod.Mixer().Live(game))
	}
	again, err := ed.OpenAsset(id)
	if err != nil || again != doc || doc.Dirty() || doc.CanUndo() || ed.Docs.AssetDocument(id) != doc {
		t.Fatal("navigation changed or duplicated the shared document", err)
	}
	checkFiles := func() {
		t.Helper()
		if got, err := s.Pipeline.SourceBytes(name); err != nil || !bytes.Equal(got, source) {
			t.Fatal("opening or zooming changed the audio source", err)
		}
		if got, err := s.Pipeline.SourceBytes(name + ".meta"); err != nil || !bytes.Equal(got, metadata) {
			t.Fatal("opening or zooming changed metadata", err)
		}
		if got, err := s.Pipeline.Artifacts().ReadFile(art.Path); err != nil || !bytes.Equal(got, artifact) {
			t.Fatal("opening or zooming changed the imported artifact", err)
		}
	}
	checkFiles()
	if err := mod.StopPreview(); err != nil {
		t.Fatal(err)
	}
	interopStep(t, s)
	clickLabel := func(name string) {
		t.Helper()
		rect, ok := findText(name)
		if !ok {
			t.Fatalf("missing audio control %q", name)
		}
		interopClick(t, s, rect.Center().X, rect.Center().Y)
		interopStep(t, s)
	}
	for _, point := range []struct {
		x    float32
		kind int
	}{{200, 0}, {200, 1}, {650, 0}, {650, 2}} {
		if !sdl.TestPointerEvent(left.X+point.x, left.Center().Y, point.kind) {
			t.Fatal("cannot select PCM")
		}
		interopStep(t, s)
	}
	clickLabel("Loop selection")
	clickLabel("Fade in")
	read := func() (ops int, loop bool, bpm float64) {
		t.Helper()
		d, present, err := audiosidecar.Decode(doc.Metadata.Code.Bytes(), doc.Path)
		if err != nil || !present {
			t.Fatalf("missing edits %v", err)
		}
		return len(d.Operations), d.Loop != nil, d.BPM
	}
	if ops, loop, _ := read(); ops != 1 || !loop {
		t.Fatal("missing loop or edit", ops, loop)
	}
	clickLabel("Undo")
	if ops, loop, _ := read(); ops != 0 || !loop {
		t.Fatal("undo changed loop", ops, loop)
	}
	clickLabel("Redo")
	clickLabel("Apply grid")
	if ops, loop, bpm := read(); ops != 1 || !loop || bpm != 120 {
		t.Fatal("missing beat grid", ops, loop, bpm)
	}
	if path := os.Getenv("AEGO_AUDIO_WORKSPACE_SHOT"); path != "" {
		var shot *image.RGBA
		var shotErr error
		s.Engine.CaptureFrame(func(img *image.RGBA, err error) { shot, shotErr = img, err })
		interopStep(t, s)
		if shotErr != nil || shot == nil {
			t.Fatal("audio workspace capture failed", shotErr)
		}
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, shot); err != nil {
			f.Close()
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := findText("1.2"); !ok {
		d, _, _ := audiosidecar.Decode(doc.Metadata.Code.Bytes(), doc.Path)
		t.Fatal("visible beat missing from grid", visible(), d.Downbeat, d.BeatsPerBar, ed.UI.Size())
	}
	checkFiles()
}

func TestAudioDocumentScoreNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	t.Setenv("SDL_AUDIODRIVER", "dummy")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	bundle := i18n.Default()
	oldLanguage := bundle.Language()
	defer bundle.SetLanguage(oldLanguage)
	bundle.SetLanguage(i18n.English)
	p := newProject(t)
	s, err := Open(p, Config{Hidden: true, NoWatch: true, Width: 1280, Height: 900, Logger: log.Nop()})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	interopStep(t, s)
	ed, ws := s.App.Context(), s.App.Workspace()
	if !ws.Switch(workspace.Audio) {
		t.Fatal("Audio workspace is unavailable")
	}
	pcm := make([]float32, 48000*2)
	for frame := range 48000 {
		pcm[frame*2] = .6 * float32(math.Sin(float64(frame)*.03))
		pcm[frame*2+1] = .2 * float32(math.Sin(float64(frame)*.05))
	}
	source := wav.Encode(pcm, 48000, 2, wav.EncodeOptions{Float: true})
	const name = "assets/generated-audio.wav"
	id, err := assetops.CreateFile(ed, name, source)
	if err != nil {
		t.Fatal("create and import synthetic audio", err)
	}
	raw := fmt.Sprintf(`data version=1 type="audio.MusicScore" {
 entry="dock"
 sections=[{id="dock" snapshot=conversation milliBPM=120000 beats=4 unit=4}, {id="tower" milliBPM=120000 beats=4 unit=4}]
 stems=[{section="dock" id="waves" output="music" clip=asset("%[1]s") gain=0.5 enabled=true}, {section="dock" id="drums" output="music" clip=asset("%[1]s") gain=0.2}, {section="tower" id="radio" output="music" clip=asset("%[1]s") gain=0.3 enabled=true}]
 transitions=[{from="dock" to="tower" boundary="now" curve="crossfade" fade=0.02}]
}`, id.String())
	scoreID, err := assetops.CreateFile(ed, "assets/harbor.aedata", []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := ed.OpenAsset(scoreID)
	if err != nil || doc == nil || !doc.Capabilities.Has(document.Preview) {
		t.Fatal("missing score document", err)
	}
	panelID := "asset.document/" + scoreID.String()
	if !ws.Visible(panelID) || !ws.ToggleMaximize(panelID) {
		t.Fatal("score not visible")
	}
	mod := audio.ModuleOf(s.Engine)
	if mod == nil || mod.Mixer() == nil {
		t.Fatal("missing audio")
	}
	step := func() { interopStep(t, s); interopStep(t, s) }
	step()
	lookup := func(prefix string) (mathx.Rect, bool) {
		panel, _ := ws.Tree.PanelRect(panelID)
		ui := ed.UI
		var best mathx.Rect
		for _, item := range s.App.UIList().TestDrawnItems(mathx.Rect{W: ui.Size().X, H: ui.Size().Y}, ui.Font(), prefix, 0, 0) {
			mid := item.Bounds.Center()
			if panel.Contains(mid) && item.Clip.Contains(mid) && (best.H == 0 || item.Bounds.Y < best.Y) {
				best = item.Bounds
			}
		}
		return best, best.H != 0
	}
	label := func(prefix string) mathx.Rect {
		t.Helper()
		if r, ok := lookup(prefix); ok {
			return r
		}
		t.Fatalf("missing score label %q", prefix)
		return mathx.Rect{}
	}
	hint := label("Choose a section")
	first := label("dock")
	if first.Y >= hint.Y || label("Music Score").Y <= hint.Y || doc.Icon != "audio.score" || ws.Tree.Icon(panelID) != doc.Icon || !doc.Capabilities.Has(document.Preview) {
		t.Fatal("score controls obscured or icon missing", first, hint, doc.Icon)
	}
	w := ed.UI.Theme.RowHeight + 4
	button := func(i int) {
		t.Helper()
		interopClick(t, s, hint.X+6+w*(float32(i)+.5), first.Center().Y)
		step()
	}
	button(0)
	drums := label("drums · Muted")
	interopClick(t, s, drums.Center().X, drums.Center().Y)
	step()
	label("drums · On")
	if path := os.Getenv("AEGO_SCORE_WORKSPACE_SHOT"); path != "" {
		var shot *image.RGBA
		var shotErr error
		s.Engine.CaptureFrame(func(img *image.RGBA, err error) { shot, shotErr = img, err })
		interopStep(t, s)
		if shotErr != nil || shot == nil {
			t.Fatal("audio workspace capture failed", shotErr)
		}
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, shot); err != nil {
			f.Close()
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}

	interopClick(t, s, first.Center().X, first.Center().Y)
	step()
	to := label("tower")
	if to.Y > first.Y+ed.UI.Theme.RowHeight*5 {
		t.Fatal("section picker failed to open", first, to)
	}
	interopClick(t, s, to.Center().X, to.Center().Y)
	step()
	button(2)
	label("radio · On")
	model, ok := doc.Binding.Model.(*dataedit.Doc)
	if !ok {
		t.Fatal("missing effective score")
	}
	entry, ok := model.Type.Field("entry")
	if !ok {
		t.Fatal("no entry")
	}
	if err = model.Set(entry, schema.String("tower"), true); err != nil {
		t.Fatal(err)
	}
	step()
	label("Choose a section")
	button(0)
	label("radio · On")
	if err = ed.UndoAsset(doc); err != nil {
		t.Fatal(err)
	}
	step()
	button(0)
	label("drums · Muted")
	if err = ed.RedoAsset(doc); err != nil {
		t.Fatal(err)
	}
	step()
	if err = ed.SaveAsset(doc); err != nil {
		t.Fatal(err)
	}
	step()
	button(0)
	label("radio · On")
	if err = ed.Docs.CloseAsset(scoreID, false); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second * 3)
	for mod.Mixer().Active() > 0 && time.Now().Before(deadline) {
		interopStep(t, s)
	}
	if mod.Mixer().Active() != 0 {
		t.Fatal("score still playing after close")
	}
	reopened, err := ed.OpenAsset(scoreID)
	if err != nil || reopened == nil {
		t.Fatal("reopen", err)
	}
	saved := (*audio.MusicScore)(reopened.Binding.Model.(*dataedit.Doc).Ptr())
	if saved.Entry != "tower" || saved.Sections[0].Snapshot != audio.MixConversation || saved.Stems[0].Output != "music" || saved.Stems[1].Enabled || saved.Transitions[0].Curve != "crossfade" {
		t.Fatalf("reopened %+v", saved)
	}
}
