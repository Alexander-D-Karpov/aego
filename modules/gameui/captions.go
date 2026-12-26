package gameui

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"unicode/utf8"

	access "go.akarpov.ru/aego/contracts/accessibility"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/format/locales"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/render/text/shaped"
)

// Caption.Start is a delay in seconds from submission. Zero duration requires ClearCaption.
type Caption struct {
	ID, Speaker, Key string
	Args             locales.Args
	Player, Priority int
	Sound, Unscaled  bool
	Start, Duration  float32
	Style            *CaptionStyle
}
type CaptionStyle struct {
	Size            float32
	Ink, Background mathx.Color
	Align           string
	Lines           int
	ShowSpeaker     bool
}
type timedCue struct {
	Caption
	elapsed float64
	bytes   int
}
type captions struct {
	queue         []timedCue
	speech, sound bool
	style         CaptionStyle
	runs          [5][2]textRun
	gaps          [5]float32
	skipped       uint64
	reason        string
}

const maxCaptions = 32

func defaultCaptionStyle() CaptionStyle {
	return CaptionStyle{Size: 22, Ink: mathx.White, Background: mathx.Color{A: .82}, Align: "center", Lines: 3, ShowSpeaker: true}
}
func (h *Host) readCaptionStyle() {
	st := h.settings
	c := &h.captions
	if st.Key(h.accessKeys.Subtitles) == 0 {
		return
	}
	c.speech, c.sound = st.Bool(st.Key(h.accessKeys.Subtitles)), st.Bool(st.Key(h.accessKeys.Sounds))
	a := defaultCaptionStyle()
	if st.Key(h.accessKeys.Size) != 0 {
		a.Size = float32(st.Float(st.Key(h.accessKeys.Size)))
		a.Ink = st.Value(st.Key(h.accessKeys.Ink)).C
		a.Background = st.Value(st.Key(h.accessKeys.Background)).C
		a.Background.A *= float32(st.Float(st.Key(h.accessKeys.Opacity)))
		a.ShowSpeaker = st.Bool(st.Key(h.accessKeys.Speaker))
		a.Align = st.ChoiceName(st.Key(h.accessKeys.Alignment))
		a.Lines = int(st.Int(st.Key(h.accessKeys.Lines)))
	}
	c.style = a
}
func (h *Host) EnableCaptions(speech, sound bool) {
	h.captions.speech, h.captions.sound = speech, sound
}
func (h *Host) ReserveCaptionHUD(player int, bottom float32) bool {
	if player < -1 || player >= 4 || !(bottom >= 0 && bottom < 1) {
		return false
	}
	h.captions.gaps[player+1] = bottom
	return true
}
func (h *Host) CaptionDrops() (uint64, string) { return h.captions.skipped, h.captions.reason }
func (h *Host) ShowCaption(c Caption) error {
	if c.ID == "" || len(c.ID) > 128 || len(c.Speaker) > 512 || len(c.Args) > 32 || c.Key == "" || len(c.Key) > 512 || c.Player < -1 || c.Player >= 4 || !(c.Duration >= 0 && c.Duration <= 86400 && c.Start >= 0 && c.Start <= 86400) || !utf8.ValidString(c.ID) || !utf8.ValidString(c.Speaker) || !utf8.ValidString(c.Key) {
		return fmt.Errorf("invalid caption ID, text, player or timing")
	}
	n := len(c.ID) + len(c.Speaker) + len(c.Key)
	for k, v := range c.Args {
		n += len(k) + len(v.Text) + 64
		if n > 8192 || !utf8.ValidString(k) || !utf8.ValidString(v.Text) {
			return fmt.Errorf("invalid caption argument or text exceeds 8 KiB")
		}
	}
	if c.Style != nil {
		style := *c.Style
		if !(style.Size >= 10 && style.Size <= 128 && style.Lines >= 1 && style.Lines <= 8) || (style.Align != "start" && style.Align != "center" && style.Align != "end") {
			return fmt.Errorf("invalid caption style")
		}
		for _, col := range []mathx.Color{style.Ink, style.Background} {
			if !(col.R >= 0 && col.R <= 1 && col.G >= 0 && col.G <= 1 && col.B >= 0 && col.B <= 1 && col.A >= 0 && col.A <= 1) {
				return fmt.Errorf("invalid caption color")
			}
		}
		c.Style = &style
	}
	c.Args = maps.Clone(c.Args)
	h.ClearCaption(c.ID)
	q := &h.captions
	q.queue = append(q.queue, timedCue{Caption: c, bytes: n})
	slices.SortFunc(q.queue, func(a, b timedCue) int {
		if d := cmp.Compare(b.Priority, a.Priority); d != 0 {
			return d
		}
		return cmp.Compare(a.ID, b.ID)
	})
	if len(q.queue) > maxCaptions {
		last := q.queue[maxCaptions].ID
		q.queue[maxCaptions] = timedCue{}
		q.queue = q.queue[:maxCaptions]
		q.skipped++
		q.reason = "caption queue full · " + last
		if last == c.ID {
			return fmt.Errorf("%s", q.reason)
		}
	}
	return nil
}
func (h *Host) ClearCaption(id string) bool {
	for i := range h.captions.queue {
		if h.captions.queue[i].ID == id {
			h.captions.queue = slices.Delete(h.captions.queue, i, i+1)
			return true
		}
	}
	return false
}
func (h *Host) advanceCaptions(real, game float32) {
	h.quiet -= max(0, real)
	queue := h.captions.queue
	n := 0
	for _, cue := range queue {
		dt := game
		if cue.Unscaled {
			dt = real
		}
		cue.elapsed += float64(max(0, dt))
		if cue.Duration > 0 && cue.elapsed >= float64(cue.Start)+float64(cue.Duration) {
			continue
		}
		queue[n] = cue
		n++
	}
	clear(queue[n:])
	h.captions.queue = queue[:n]
}

type VisibleCaption struct {
	ID, Text string
	Player   int
	Sound    bool
	Style    CaptionStyle
}

func (h *Host) ActiveCaption(player int) (VisibleCaption, bool) {
	return h.captionIn(player, false)
}

func (h *Host) hasCaptions() bool {
	if len(h.captions.queue) > 0 {
		return true
	}
	src, ok := engine.ServiceOf[access.CaptionSource](h.world, access.DialogueCaptions)
	return ok && src.HasCaptions()
}

func (h *Host) captionIn(player int, top bool) (VisibleCaption, bool) {
	c := &h.captions
	var current access.Caption
	if src, ok := engine.ServiceOf[access.CaptionSource](h.world, access.DialogueCaptions); ok {
		if cue, found := src.CurrentCaption(player, top); found && (cue.Sound && c.sound || !cue.Sound && c.speech) {
			current = cue
		}
	}
	var selected *Caption
	if !top {
		for i := range c.queue {
			cue := &c.queue[i]
			if cue.Player != player || cue.elapsed < float64(cue.Start) || cue.Sound && !c.sound || !cue.Sound && !c.speech {
				continue
			}
			selected = &cue.Caption
			break
		}
	}
	var authored Caption
	var align string
	if current.ID != "" && (selected == nil || current.Priority > selected.Priority) {
		authored = Caption{ID: current.ID, Key: current.Key, Sound: current.Sound, Player: player}
		if current.SpeakerKey != "" {
			authored.Speaker = h.Translate(current.SpeakerKey, nil).Text
		}
		selected = &authored
		align = current.Alignment
	}
	if selected == nil {
		return VisibleCaption{}, false
	}
	cue := selected
	a := c.style
	if a.Size == 0 {
		a = defaultCaptionStyle()
	}
	if align != "" {
		a.Align = align
	}
	if cue.Style != nil {
		a = *cue.Style
	}
	if h.contrast {
		a.Background = mathx.Gray(0)
		a.Ink = mathx.White
	}
	text := h.Translate(cue.Key, cue.Args).Text
	if cue.Speaker != "" && a.ShowSpeaker {
		text = cue.Speaker + " — " + text
	}
	return VisibleCaption{ID: cue.ID, Text: text, Player: player, Sound: cue.Sound, Style: a}, true
}
func (h *Host) captionArea(player, width, height int) mathx.Rect {
	in := h.surface
	dpi := max(1, in.Density)
	w, heightF := float32(width)/dpi, float32(height)/dpi
	outer := mathx.Rect{W: w, H: heightF}
	if player >= 0 {
		r := h.outputArea(player, width, height)
		outer = mathx.Rect{X: r.X / dpi, Y: r.Y / dpi, W: r.W / dpi, H: r.H / dpi}
	}
	safe := in.SafeInsets
	x := max(outer.X, safe[0]) + h.safePadding
	y := max(outer.Y, safe[1]) + h.safePadding
	right := min(outer.X+outer.W, w-safe[2]) - h.safePadding
	bottom := min(outer.Y+outer.H*(1-h.captions.gaps[player+1]), heightF-safe[3]) - h.safePadding
	return mathx.Rect{X: x, Y: y, W: max(0, right-x), H: max(0, bottom-y)}
}
func (h *Host) paintCaptions(width, height int) {
	for p := -1; p < 4; p++ {
		bottom, b := h.captionIn(p, false)
		top, t := h.captionIn(p, true)
		if !b && !t {
			continue
		}
		area := h.captionArea(p, width, height)
		if b && t {
			area.H *= .5
		}
		if t {
			h.paintCaption(p, 1, area, top)
		}
		if b {
			if t {
				area.Y += area.H
			}
			h.paintCaption(p, 0, area, bottom)
		}
	}
}

func (h *Host) paintCaption(p, region int, r mathx.Rect, c VisibleCaption) {
	if r.W < 32 || r.H < 20 {
		return
	}
	box, style, custom := h.captionPanel(p, region, r)
	if custom {
		r = box
	}
	run := &h.captions.runs[p+1][region]
	a := c.Style
	if custom {
		a = h.captionTheme(style, a)
	}
	run.align = a.Align
	size := min(a.Size*max(1, h.textScale), r.H*.65)
	req := shaped.Request{Text: c.Text, Language: h.Language(), RTL: h.lang.game != nil && h.lang.game.RTL(), Size: size, Width: max(1, r.W-28)}
	if req.RTL {
		switch run.align {
		case "start":
			run.align = "end"
		case "end":
			run.align = "start"
		}
	}
	st := uidoc.Style{Ink: a.Ink, Font: style.Font}
	var rev uint32
	if h.assets != nil {
		rev = h.assets.Generation()
	}
	var issue error
	b := h.typeset(run, req, st, min(a.Lines, max(1, int((r.H-16)/(size*1.25)))), rev, &issue)
	if issue != nil {
		h.captions.reason = issue.Error()
	}
	y := r.Y + max(0, r.H-b.Y-20)
	if region == 1 {
		y = r.Y + min(float32(8), max(0, r.H-b.Y-12))
	}
	panel := mathx.Rect{X: r.X + 4, Y: y, W: r.W - 8, H: min(r.H, b.Y+12)}
	h.list.PushClip(r)
	h.list.Rect(panel, a.Background)
	if custom && style.BorderWidth > 0 && style.Border.A > 0 {
		l := paintList{h.list, 1 / max(1, h.surface.Density)}
		l.outline(panel, style.Border, style.BorderWidth)
	}
	panel.X += 10
	panel.W -= 20
	if err := h.fonts.paint(h.list, panel, run, st, max(1, h.surface.Density)); err != nil {
		h.captions.reason = err.Error()
	}
	h.list.PopClip()
}
