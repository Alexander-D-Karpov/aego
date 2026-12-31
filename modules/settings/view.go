package settings

import (
	"slices"
	"strings"

	"go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/core/clock"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/core/rewind"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/schema"
	es "go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/engine/settings/settingsui"
	"go.akarpov.ru/aego/format/locales"
	raw "go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/render"
	"go.akarpov.ru/aego/render/text"
	"go.akarpov.ru/aego/render/view"
	"go.akarpov.ru/aego/scene/frame"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/draw"
	"go.akarpov.ru/aego/ui/theme"
	"go.akarpov.ru/aego/ui/widgets"
)

const uiScaleKey = "display.uiScale"

type View struct {
	st                *es.Store
	world             *engine.World
	ui                *core.Context
	in                raw.State
	ed                settingsui.Editor
	platformLanguages []string
	bar               widgets.ScrollState
	open              bool
	openedFrame       uint64
	pauseToken        clock.PauseToken
	cat               string
	keys              []es.Key
	draft             *es.Draft
	search            string
	defaultsPending   bool
	screen            inputactions.SettingsScreen
	owner             int
	scroll            float32
	content           float32
	note              string
	uiKey             es.Key
}

func NewView(st *es.Store, w *engine.World) *View {
	return &View{st: st, world: w, draft: st.Edit(), uiKey: st.Key(uiScaleKey)}
}

type menuKey struct {
	document    bool
	token       clock.PauseToken
	openedFrame uint64
}

func (*menuKey) Size() int { return 24 }
func (v *View) Capture(reuse rewind.Key) rewind.Key {
	k, _ := reuse.(*menuKey)
	if k == nil {
		k = &menuKey{}
	}
	k.token, k.openedFrame = v.pauseToken, v.openedFrame
	k.document = v.InDocument()
	return k
}
func (v *View) Restore(key rewind.Key) {
	k := key.(*menuKey)
	v.pauseToken, v.openedFrame = k.token, k.openedFrame
	v.open = k.token != 0
	v.screen = nil
	if k.document && v.open {
		v.screen, _ = engine.ServiceOf[inputactions.SettingsScreen](v.world, inputactions.RouterID)
	}
	v.ed.Cancel()
	v.draft.Revert()
	v.defaultsPending = false
	v.note = ""
	if v.open {
		v.refresh()
	}
}
func (v *View) Hash(h *rewind.Hasher) {
	if v.open {
		h.String("settings.menu")
		h.U64(uint64(v.pauseToken))
	}
}

func (v *View) SetOwner(p int) {
	if v.owner != p && v.open {
		v.Close()
	}
	v.owner = p
}
func (v *View) Opened() bool {
	return v.open
}

func (v *View) Open() {
	if v.open {
		return
	}
	v.open = true
	if t := v.world.Time; t != nil {
		v.openedFrame = t.Frame()
		v.pauseToken = t.AcquirePause()
		if v.pauseToken == 0 {
			v.open = false
			return
		}
	}
	v.draft.Revert()
	if router, ok := engine.ServiceOf[inputactions.SettingsScreen](v.world, inputactions.RouterID); ok && router.OpenPreferences() {
		v.screen = router
		return
	}
	if cats := v.cats(); v.cat == "" && len(cats) > 0 {
		v.cat = cats[0]
	}
	v.refresh()
}

func (v *View) Close() {
	if !v.open {
		return
	}
	v.open = false
	if v.st != nil {
		_ = v.st.RevertPending()
	}
	if v.screen != nil {
		v.screen.ClosePreferences()
		v.screen = nil
	}
	v.ed.Cancel()
	v.draft.Revert()
	v.defaultsPending = false
	v.note = ""
	if t := v.world.Time; t != nil {
		t.ReleasePause(v.pauseToken)
		v.pauseToken = 0
	}
}

func (v *View) InDocument() bool { return v.screen != nil && v.screen.PreferencesOpen() }

func (v *View) Shortcut() string { return ActionToggle }

func (v *View) HandleInput(in *raw.State, toggle bool) {
	if v.screen != nil {
		if toggle || !v.screen.PreferencesOpen() {
			v.Close()
		}
		return
	}
	if v.ed.Capturing() {
		return
	}
	if toggle {
		v.Toggle()
	} else if v.open && in.KeyPressed(raw.KeyEscape) && (v.world.Time == nil || v.world.Time.Frame() != v.openedFrame) {
		v.Close()
	}
}

func (v *View) Toggle() {
	if v.open {
		v.Close()
	} else {
		v.Open()
	}
}

func (v *View) shows(d *es.Desc, cat string) bool {
	return d.Flags.Has(es.User) && (d.Category == cat || (cat == es.CategoryAccessibility && d.Flags.Has(es.Accessibility)))
}

func (v *View) cats() []string {
	var out []string
	for _, c := range es.Categories {
		has := false
		v.st.Each(func(_ es.Key, d *es.Desc) { has = has || v.shows(d, c) })
		if has {
			out = append(out, c)
		}
	}
	return out
}

func (v *View) refresh() {
	v.keys = v.keys[:0]
	query := strings.TrimSpace(v.search)
	v.st.Each(func(k es.Key, d *es.Desc) {
		if query == "" && v.shows(d, v.cat) || query != "" && d.Flags.Has(es.User) && d.Matches(query, v.ed.Language) {
			v.keys = append(v.keys, k)
		}
	})
	slices.SortStableFunc(v.keys, func(a, b es.Key) int { return v.st.Desc(a).Order - v.st.Desc(b).Order })
	v.scroll = 0
}

func (v *View) setup(e *engine.Engine, r *render.Renderer) {
	ui := core.New(r.UIFont())
	ui.Theme = theme.Editor()
	if e != nil {
		if set, err := text.LoadSet(e.VFS(), r.Textures(), "engine://fonts", "ui", []int{12, 14, 16, 20}, []int{1, 2}); err == nil {
			ui.SetFonts(set)
		}
		if sh, err := draw.NewShapes(e.GPU(), r.Textures()); err == nil {
			ui.SetShapes(sh)
		}
	}
	v.ui = ui
}

func (v *View) setLanguage(lang string) {
	if v.ed.Language == lang {
		return
	}
	v.ed.Language = lang
	if strings.TrimSpace(v.search) != "" {
		v.ed.Cancel()
		v.refresh()
	}
}

func (v *View) draw(ctx *engine.Context, fr *frame.Runner) {
	if g, ok := engine.ServiceOf[*i18n.Game](v.world, i18n.GameService); ok {
		v.setLanguage(locales.Base(g.Language()))
	} else {
		v.setLanguage(i18n.Resolve(v.st.Value(v.st.Key(KeyLanguage)).S, v.platformLanguages, []string{"en", "ru"}))
	}
	rnd := fr.Renderer()
	out := fr.Output()
	if out.W <= 0 || out.H <= 0 {
		return
	}
	if v.ui == nil {
		v.setup(ctx.Engine, rnd)
	}
	scale := out.Scale
	if scale <= 0 {
		scale = 1
	}
	us := float32(v.st.Float(v.uiKey))
	if us <= 0 {
		us = 1
	}
	px := scale * us
	size := mathx.Vec2{X: float32(out.W) / px, Y: float32(out.H) / px}
	f := ctx.Input().Snapshot()
	f.MousePos = f.MousePos.Scale(1 / us)
	v.in.Restore(f)
	v.ui.Begin(&v.in, size, px)
	v.layout(size)
	list := v.ui.End()
	sv := view.ScreenView(out.W, out.H, px)
	sv.Target, sv.TargetW, sv.TargetH = out.Target, out.TargetW, out.TargetH
	sv.DoClear = false
	sv.Label = SystemDraw
	vf := rnd.View(sv)
	white := rnd.White()
	if font := v.ui.Font(); font != nil && !font.White.IsZero() {
		white = font.White
	}
	list.Flush(vf, v.ui.Font(), white, 0)
	vf.End()
}

func (v *View) layout(size mathx.Vec2) {
	ui := v.ui
	th := &ui.Theme
	// A script can open the view from the very same Escape edge during Update.
	t := v.world.Time
	if ui.KeyPressed(raw.KeyEscape) && !v.ed.Capturing() && (t == nil || t.Frame() != v.openedFrame) {
		v.Close()
		return
	}
	ui.Rect(mathx.Rect{W: size.X, H: size.Y}, mathx.Color{A: 0.55})
	w, h := min(860, size.X-32), min(620, size.Y-32)
	if w < 240 || h < 180 {
		return
	}
	r := mathx.Rect{X: (size.X - w) / 2, Y: (size.Y - h) / 2, W: w, H: h}
	ui.Shadow(r, th.Radius.Popup)
	ui.Box(r, th.Radius.Popup, th.Panel, th.Border)
	pad := th.Padding * 2
	head := mathx.Rect{X: r.X + pad, Y: r.Y + pad, W: r.W - 2*pad, H: th.RowHeight}
	ui.Text(i18n.T("settings.title", "Settings").In(v.ed.Language), mathx.Vec2{X: head.X, Y: ui.TextY(head)}, th.Text)
	if widgets.SearchField(ui, ui.ID("filter"), mathx.Rect{X: head.X + head.W*.43, Y: head.Y, W: head.W * .57, H: head.H}, &v.search) {
		v.ed.Cancel()
		v.refresh()
	}
	tabs := mathx.Rect{X: head.X, Y: head.Y + head.H + th.Spacing*3, W: head.W, H: th.RowHeight}
	tabs.H = v.tabs(ui, tabs)
	foot := mathx.Rect{X: head.X, Y: r.Y + r.H - pad - th.RowHeight, W: head.W, H: th.RowHeight}
	body := mathx.Rect{X: head.X, Y: tabs.Y + tabs.H + th.Spacing*4, W: head.W}
	body.H = max(0, foot.Y-th.Spacing*3-body.Y)
	if left, ok := v.st.Pending(); ok {
		banner := mathx.Rect{X: body.X, Y: body.Y + body.H - th.RowHeight, W: body.W, H: th.RowHeight}
		body.H = max(0, body.H-th.RowHeight-th.Spacing*2)
		v.confirm(ui, banner, left)
	}
	v.list(ui, body)
	v.footer(ui, foot)
}

// tabs draws the category tabs, wrapping them onto more rows on a narrow screen, and returns their height.
func (v *View) tabs(ui *core.Context, r mathx.Rect) float32 {
	x, y := r.X, r.Y
	for i, c := range v.cats() {
		label := es.CategoryIn(c, v.ed.Language)
		w := min(ui.TextSize(label).X+24, r.W)
		if x > r.X && x+w > r.X+r.W {
			x, y = r.X, y+r.H+4
		}
		on := c == v.cat
		if widgets.ToggleButton(ui, core.IDSeq(ui.ID("tab"), i), mathx.Rect{X: x, Y: y, W: w, H: r.H}, label, &on) && (c != v.cat || v.search != "") {
			v.Select(c)
		}
		x += w + 4
	}
	return y + r.H - r.Y
}

func (v *View) list(ui *core.Context, r mathx.Rect) {
	th := &ui.Theme
	if ui.MouseOver(ui.ID("scroll"), r) {
		if d := ui.ScrollY(th.RowHeight * 3); d != 0 {
			v.scroll -= d
		}
	}
	v.scroll = mathx.Clamp(v.scroll, 0, max(0, v.content-r.H))
	ui.PushClip(r)
	ui.PushCursor(core.Cursor{X: r.X, Y: r.Y - v.scroll, W: r.W - th.ScrollbarW, RowH: th.RowHeight, Pad: th.Padding, Space: th.Spacing + 2})
	start := ui.Cursor().Y
	value := v.draft.Value
	searching := strings.TrimSpace(v.search) != ""
	if len(v.keys) == 0 {
		widgets.LabelDim(ui, i18n.T("editor.projectsettings.no_setting_matches", "No setting matches").In(v.ed.Language))
	}
	for _, k := range v.keys {
		if !searching && settingsui.Paired(v.st, k) {
			continue
		}
		d := v.st.Desc(k)
		ui.PushID(d.ID)
		val := value(k)
		if m := settingsui.Partner(v.st, k); m != 0 && !searching {
			mv := value(m)
			vc, mc := v.ed.Pair(ui, v.st, k, &val, m, &mv)
			if vc {
				v.set(k, val)
			}
			if mc {
				v.set(m, mv)
			}
		} else if v.ed.Field(ui, v.st, k, &val) {
			v.set(k, val)
		}
		if hint := v.st.RestartHint(k, v.ed.Language); hint != "" {
			widgets.LabelWrapped(ui, hint, true)
		}
		if searching {
			label := d.ID + " · " + v.st.Source(k).String() + " " + v.st.Format(k) + " · " + i18n.T("settings.defaults", "Defaults").In(v.ed.Language) + " " + v.st.FormatValue(k, d.Default)
			if why := v.st.DisabledReason(k, v.ed.Language); why != "" {
				label += " · " + why
			}
			widgets.LabelDim(ui, label)
		}
		ui.PopID()
	}
	v.content = ui.Cursor().Y - start
	ui.PopCursor()
	ui.PopClip()
	track := mathx.Rect{X: r.X + r.W - th.ScrollbarW, Y: r.Y, W: th.ScrollbarW, H: r.H}
	widgets.ScrollBar(ui, ui.ID("vbar"), track, &v.scroll, v.content, r.H, &v.bar)
}

func (v *View) confirm(ui *core.Context, r mathx.Rect, left float64) {
	th := &ui.Theme
	bw := float32(90)
	ui.Text(i18n.T("settings.keep_display", "Keep these display settings? Reverting in {n} s").In(v.ed.Language, i18n.Int("n", int64(left)+1)), mathx.Vec2{X: r.X, Y: ui.TextY(r)}, th.Warn)
	if widgets.ButtonRect(ui, ui.ID("keep"), mathx.Rect{X: r.X + r.W - 2*bw - 4, Y: r.Y, W: bw, H: r.H}, i18n.T("settings.keep", "Keep").In(v.ed.Language)) {
		if err := v.st.Keep(); err != nil {
			v.note = err.Error()
			v.draft.Revert()
		}
	}
	if widgets.ButtonRect(ui, ui.ID("undo"), mathx.Rect{X: r.X + r.W - bw, Y: r.Y, W: bw, H: r.H}, i18n.T("settings.revert", "Revert").In(v.ed.Language)) {
		_ = v.st.RevertPending()
	}
}

func (v *View) footer(ui *core.Context, r mathx.Rect) {
	th := &ui.Theme
	bw := min(90, (r.W-12)/4)
	x := r.X + r.W
	button := func(name, label string) bool {
		x -= bw
		hit := widgets.ButtonRect(ui, ui.ID(name), mathx.Rect{X: x, Y: r.Y, W: bw, H: r.H}, label)
		x -= 4
		return hit
	}
	if button("close", i18n.T("settings.close", "Close").In(v.ed.Language)) {
		v.Close()
		return
	}
	label := i18n.T("settings.defaults", "Defaults").In(v.ed.Language)
	if v.defaultsPending {
		label = i18n.T("settings.confirm_reset", "Reset?").In(v.ed.Language)
	}
	if button("defaults", label) {
		if v.defaultsPending {
			for _, k := range v.keys {
				v.draft.Reset(k)
			}
		}
		v.defaultsPending = !v.defaultsPending
	}
	if button("revert", i18n.T("settings.revert", "Revert").In(v.ed.Language)) {
		v.draft.Revert()
		v.defaultsPending = false
		v.note = ""
	}
	if button("apply", i18n.T("settings.apply", "Apply").In(v.ed.Language)) && v.draft.Dirty() {
		v.apply()
	}
	if v.note != "" {
		ui.PushClip(mathx.Rect{X: r.X, Y: r.Y, W: max(0, x-r.X), H: r.H})
		ui.Text(v.note, mathx.Vec2{X: r.X, Y: ui.TextY(r)}, th.TextDim)
		ui.PopClip()
	}
}

func (v *View) set(k es.Key, val schema.Value) {
	if err := v.draft.Set(k, val); err != nil {
		v.note = err.Error()
	}
}
func (v *View) apply() {
	if err := v.draft.Apply(); err != nil {
		v.note = err.Error()
		return
	}
	v.defaultsPending = false
	v.note = ""
	if v.st.NeedsRestart() {
		v.note = i18n.T("settings.restart", "Some changes apply after a restart").In(v.ed.Language)
	}
}

func (v *View) DrawUI(ui *core.Context, size mathx.Vec2) {
	v.ui = ui
	v.layout(size)
}

func (v *View) Select(cat string) {
	v.cat = cat
	v.search = ""
	v.ed.Cancel()
	v.refresh()
}
