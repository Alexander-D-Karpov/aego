//go:build js

package web

import (
	"strconv"
	"syscall/js"
	"unicode/utf8"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/platform/input"
)

type browserInput struct {
	input, warning   js.Value
	listeners        []listener
	composing, ended bool
}

func (w *Window) SetTextInputHitTest(f func(mathx.Vec2) bool) { w.textHit = f }
func (w *Window) ownsInput(v js.Value) bool                   { return w.ime.input.Truthy() && w.ime.input.Equal(v) }
func (w *Window) focused() bool {
	active := w.p.doc.Get("activeElement")
	return active.Equal(w.canvas) || w.ownsInput(active)
}
func (p *Platform) blur() {
	if w := p.win; w != nil {
		w.primaryHeld = false
		w.ime.composing = false
	}
	p.push(platform.Event{Kind: platform.EvWindowFocusLost})
}

func (w *Window) PasteAsTextEvent() {}
func (w *Window) pasteFailure() {
	if !w.ime.input.Truthy() {
		return
	}
	if !w.ime.warning.Truthy() {
		w.ime.warning = w.p.doc.Call("createElement", "div")
		a := w.ime.warning
		a.Call("setAttribute", "role", "alert")
		a.Get("style").Set("cssText", "position:fixed;bottom:1rem;left:1rem;padding:.6rem;background:#211b19;color:#fff;z-index:2147483647;pointer-events:none")
		w.p.doc.Get("body").Call("appendChild", a)
	}
	msg := "Cannot paste. Check clipboard access or paste a shorter text."
	lang := w.p.doc.Get("documentElement").Get("lang").String()
	if len(lang) >= 2 && lang[:2] == "ru" {
		msg = "Не удалось вставить текст. Проверьте доступ к буферу обмена или сократите текст."
	}
	w.ime.warning.Set("textContent", msg)
}

func (w *Window) commitText(text string) {
	if text == "" || len(text) > 256<<10 {
		return
	}
	if w.ime.warning.Truthy() {
		w.ime.warning.Call("remove")
		w.ime.warning = js.Undefined()
	}
	ev := platform.Event{Kind: platform.EvTextInput}
	ev.SetText(text)
	w.p.push(ev)
}

func inputData(e js.Value) string {
	if d := e.Get("data"); d.Type() == js.TypeString {
		return d.String()
	}
	return ""
}

func (w *Window) openIME() {
	p := w.p
	if !p.doc.Get("body").Truthy() || w.closed {
		return
	}
	if w.ime.input.Truthy() {
		w.ime.input.Call("focus", map[string]any{"preventScroll": true})
		return
	}
	el := p.doc.Call("createElement", "textarea")
	w.ime.input = el
	el.Call("setAttribute", "data-aego-input", "")
	el.Call("setAttribute", "aria-label", "Aego")
	el.Call("setAttribute", "autocapitalize", "off")
	el.Set("autocomplete", "off")
	el.Set("spellcheck", false)
	el.Set("tabIndex", -1)
	el.Get("style").Set("cssText", "position:fixed;top:0;left:0;width:2px;height:16px;pointer-events:none;opacity:0;font-size:16px;border:none;padding:0;overflow:hidden;resize:none")
	p.doc.Get("body").Call("appendChild", el)
	on := func(name string, fn func(js.Value)) {
		f := js.FuncOf(func(_ js.Value, args []js.Value) any {
			if w.ownsInput(el) && len(args) > 0 && (name == "blur" || w.ownsInput(p.doc.Get("activeElement"))) {
				fn(args[0])
			}
			return nil
		})
		el.Call("addEventListener", name, f)
		w.ime.listeners = append(w.ime.listeners, listener{el, name, f})
	}
	on("blur", func(e js.Value) {
		if !e.Get("relatedTarget").Equal(w.canvas) {
			p.blur()
		}
	})
	on("keydown", func(e js.Value) {
		if w.ime.composing || e.Get("isComposing").Truthy() || e.Get("keyCode").Equal(js.ValueOf(229)) {
			return
		}
		w.ime.ended = false
		p.key(e, true)
	})
	on("keyup", func(e js.Value) { p.key(e, false) })
	on("compositionstart", func(js.Value) {
		w.ime.composing, w.ime.ended = true, false
		p.push(platform.Event{Kind: platform.EvTextEditing})
	})
	on("compositionupdate", func(e js.Value) {
		if !w.ime.composing {
			return
		}
		str := inputData(e)
		p.push(platform.Event{Kind: platform.EvTextEditing, Str: str, EditStart: int32(utf8.RuneCountInString(str))})
	})
	on("compositionend", func(e js.Value) {
		if !w.ime.composing {
			return
		}
		w.ime.composing, w.ime.ended = false, true
		p.push(platform.Event{Kind: platform.EvTextEditing})
		w.commitText(inputData(e))
		el.Set("value", "")
	})
	on("beforeinput", func(e js.Value) {
		if w.ime.composing || e.Get("isComposing").Truthy() {
			return
		}
		typ := e.Get("inputType").String()
		if typ == "insertFromComposition" || typ == "insertCompositionText" || typ == "insertFromPaste" {
			if e.Get("cancelable").Truthy() {
				prevent(e)
			}
			return
		}
		w.ime.ended = false
		if !e.Get("cancelable").Truthy() {
			return
		}
		switch typ {
		case "insertText", "insertReplacementText":
			if data := inputData(e); data != "" {
				prevent(e)
				w.commitText(data)
			}
		case "deleteContentBackward", "deleteContentForward", "insertLineBreak", "insertParagraph":
			prevent(e)
			key := input.KeyEnter
			if typ == "deleteContentBackward" {
				key = input.KeyBackspace
			}
			if typ == "deleteContentForward" {
				key = input.KeyDelete
			}
			p.push(platform.Event{Kind: platform.EvKeyDown, Key: input.KeyEvent{Scan: key}})
			p.push(platform.Event{Kind: platform.EvKeyUp, Key: input.KeyEvent{Scan: key}})
		}
	})
	on("input", func(e js.Value) {
		if w.ime.composing || e.Get("isComposing").Truthy() {
			return
		}
		typ := e.Get("inputType").String()
		if !w.ime.ended && typ != "insertFromComposition" && typ != "insertCompositionText" && typ != "insertFromPaste" {
			str := inputData(e)
			if str == "" {
				str = el.Get("value").String()
			}
			w.commitText(str)
		}
		w.ime.ended = false
		el.Set("value", "")
	})
	el.Call("focus", map[string]any{"preventScroll": true})
}

func (w *Window) closeIME() {
	el := w.ime.input
	if !el.Truthy() {
		return
	}
	restore := w.ownsInput(w.p.doc.Get("activeElement"))
	for _, l := range w.ime.listeners {
		el.Call("removeEventListener", l.name, l.fn)
		l.fn.Release()
	}
	if w.ime.warning.Truthy() {
		w.ime.warning.Call("remove")
	}
	w.ime = browserInput{}
	el.Call("remove")
	if restore && !w.closed {
		try(w.canvas, "focus", map[string]any{"preventScroll": true})
	}
}

func (w *Window) SetTextInputArea(r mathx.Rect, cursor int) {
	if !w.ime.input.Truthy() {
		return
	}
	bounds := w.canvas.Call("getBoundingClientRect")
	style := w.ime.input.Get("style")
	px := func(n float64) string { return strconv.FormatFloat(n, 'f', 1, 64) + "px" }
	style.Set("left", px(bounds.Get("left").Float()+float64(r.X)+float64(cursor)))
	style.Set("top", px(bounds.Get("top").Float()+float64(r.Y)))
	style.Set("height", px(float64(max(1, r.H))))
}
