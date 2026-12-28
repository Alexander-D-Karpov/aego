package projectsettings

import (
	"strings"
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/render/text"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/theme"
)

type memoryClipboard struct{ value string }

func (m *memoryClipboard) Text() string     { return m.value }
func (m *memoryClipboard) SetText(s string) { m.value = s }

func TestProfileTransferButtons(t *testing.T) {
	tr := i18n.Default()
	defer tr.SetLanguage(tr.Language())
	for _, lang := range []string{"en", "ru"} {
		tr.SetLanguage(lang)
		var p profileTools
		ui := core.New(text.NewFont(14, 1, 18, 14))
		ui.Theme = theme.Editor()
		if lang == "ru" {
			ui.Theme = theme.Light()
		}
		clip := &memoryClipboard{}
		ui.Clipboard = clip
		st := settings.New()
		k, err := st.Register(settings.Desc{ID: "vendor.caption", Owner: "vendor", Kind: schema.KindBool, Flags: settings.User | settings.Portable})
		if err != nil {
			t.Fatal(err)
		}
		st.Freeze()
		tx := st.Begin()
		if err = tx.Set(k, schema.Bool(true)); err != nil {
			t.Fatal(err)
		}
		if err = tx.Apply(); err != nil {
			t.Fatal(err)
		}
		in := new(input.State)
		root := t.TempDir()
		frame := func() {
			ui.Begin(in, mathx.Vec2{X: 1300, Y: 520}, 1)
			ui.PushCursor(core.Cursor{W: 1290, RowH: 24})
			p.draw(ui, root, st)
			ui.PopCursor()
			ui.End()
			in.BeginFrame()
		}
		click := func(row float32) {
			pos := mathx.Vec2{X: 28, Y: 24*row + 12}
			in.ApplyMouseMove(pos, mathx.Vec2{})
			in.ApplyMouseDown(pos, input.MouseLeft)
			frame()
			in.ApplyMouseUp(pos, input.MouseLeft)
			frame()
			frame()
		}
		frame()
		click(0)
		click(2)
		if !strings.Contains(clip.value, "vendor.caption=true") {
			t.Fatal(lang, "copy", clip.value, p.open)
		}
		clip.value = strings.ReplaceAll(clip.value, "true", "false")
		click(4)
		if p.draft == nil || !st.Bool(k) {
			t.Fatal(lang, "preview", p.status)
		}
		click(3)
		if p.draft != nil || st.Bool(k) {
			t.Fatal(lang, "apply", p.status)
		}
	}
}
