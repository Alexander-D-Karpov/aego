package gameui

import (
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/script/bind"
)

const ScriptModule = "aego/ui"

func installScript(m *bind.Module) {
	bind.Handle(m, "Element", false, func(k uint64) ElementRef { return ElementRef(k) }, func(v ElementRef) uint64 { return uint64(v) }, bind.Doc("Element identifies a placement while its UI root is mounted. Find it again after closing or loading a new document."))
	installLanguage(m)
	bind.Func4(m, "QueueButton", func(c *bind.Ctx, root ElementRef, action, payload string, player int64) bool {
		return player >= 0 && player < 4 && Of(c.World).QueueButton(root, action, payload, int(player))
	}, bind.Params("root", "action", "payload", "player"), bind.Doc("QueueButton queues a visible command button for the next input tick. Requires a unique action, matching nonempty payload and scriptEvent=OnUICommand. Playback uses recorded input."))
	bind.Func5(m, "Subtitle", func(c *bind.Ctx, id, speaker, key string, seconds float32, p int64) bool {
		if p < -1 || p >= 4 {
			return false
		}
		return Of(c.World).ShowCaption(Caption{ID: id, Speaker: speaker, Key: key, Duration: seconds, Player: int(p)}) == nil
	}, bind.Params("id", "speaker", "key", "seconds", "player"), bind.Doc("Subtitle posts a localized game-time speech cue. Use a duration of zero for manual removal and player −1 for shared output."))
	bind.Func4(m, "SoundCaption", func(c *bind.Ctx, id, key string, seconds float32, p int64) bool {
		if p < -1 || p >= 4 {
			return false
		}
		return Of(c.World).ShowCaption(Caption{ID: id, Key: key, Duration: seconds, Player: int(p), Sound: true}) == nil
	}, bind.Params("id", "key", "seconds", "player"), bind.Doc("SoundCaption posts a localized description of a sound independently of audio playback, even while muted."))
	bind.Func1(m, "ClearCaption", func(c *bind.Ctx, id string) bool { return Of(c.World).ClearCaption(id) }, bind.Params("id"), bind.Doc("ClearCaption removes the pending or visible cue with this ID."))
	bind.Func1(m, "Open", func(c *bind.Ctx, n scene.NodeHandle) ElementRef { return Of(c.World).Open(n) }, bind.Params("owner"), bind.Doc("Open shows the UI Root on the owner node and returns its root element."))
	bind.Func2(m, "Find", func(c *bind.Ctx, e ElementRef, name string) ElementRef { return Of(c.World).Find(e, name) }, bind.Params("parent", "idOrName"), bind.Doc("Find returns a descendant by placement ID or unique name. An ambiguous name returns nil."))
	bind.Func2(m, "TextTarget", func(c *bind.Ctx, ref ElementRef, name string) ElementRef { return Of(c.World).TextTarget(ref, name) }, bind.Params("parent", "parameter"), bind.Doc("TextTarget finds the unique label bound to a text parameter in a screen or subtree. Missing and ambiguous roles return nil."))
	bind.Func1(m, "Graphemes", func(c *bind.Ctx, text string) int64 { return int64(Graphemes(text)) }, bind.Params("text"), bind.Doc("Graphemes counts extended grapheme clusters in a UI string. Invalid text or a string over 65536 bytes returns −1."))
	bind.Func2(m, "Reveal", func(c *bind.Ctx, ref ElementRef, count int64) bool { return Of(c.World).Reveal(ref, count) }, bind.Params("label", "count"), bind.Doc("Reveal shows the first count graphemes of a label without changing its layout. A ligature appears as a unit. Use −1 to show the whole label."))
	bind.Func1(m, "Valid", func(c *bind.Ctx, e ElementRef) bool { return Of(c.World).Valid(e) }, bind.Params("element"), bind.Doc("Valid reports whether the screen still owns this element."))
	bind.Func1(m, "Visible", func(c *bind.Ctx, e ElementRef) bool { return Of(c.World).Visible(e) }, bind.Params("element"), bind.Doc("Visible reports whether the last layout gives the element a nonempty visible area."))
	bind.Func2(m, "Focus", func(c *bind.Ctx, e ElementRef, p int64) bool {
		return p >= 0 && p < 4 && Of(c.World).RequestFocus(e, int(p))
	}, bind.Params("element", "player"), bind.Doc("Focus reveals an enabled control for its player. A modal outside that control blocks the request."))
	bind.Func1(m, "Close", func(c *bind.Ctx, e ElementRef) bool { return Of(c.World).CloseScreen(e) }, bind.Params("element"), bind.Doc("Close hides the owning screen and invalidates its element handles."))
	bind.Func2(m, "Attach", func(c *bind.Ctx, e ElementRef, n scene.NodeHandle) bool { return Of(c.World).AttachModel(e, n) }, bind.Params("element", "model"), bind.Doc("Attach reads component and script bindings from a scene node. The default is the UI Root owner."))
	bind.Func5(m, "SetMargins", func(c *bind.Ctx, root ElementRef, left, top, right, bottom float32) bool {
		return Of(c.World).SetMargins(root, left, top, right, bottom)
	}, bind.Params("element", "left", "top", "right", "bottom"), bind.Doc("SetMargins reserves fractions of the owning screen’s safe area. Each pair of opposite margins must sum to less than one."))
	bind.Proc3(m, "PreviewAccess", func(c *bind.Ctx, contrast, reduce, captions bool) {
		h := Of(c.World)
		h.SetHighContrast(contrast)
		h.SetReducedMotion(reduce)
		h.EnableCaptions(captions, captions)
	}, bind.Params("contrast", "reducedMotion", "captions"), bind.Doc("PreviewAccess tries contrast, reduced motion and captions in this world without saving the profile."))
	bind.Func3(m, "SetSlot", func(c *bind.Ctx, e ElementRef, item, kind string) bool { return Of(c.World).SetSlot(e, item, kind) }, bind.Params("slot", "item", "kind"), bind.Doc("SetSlot restores a compatible item without triggering a drop. Clear a slot with two empty strings."))
	bind.Func3(m, "SetText", func(c *bind.Ctx, e ElementRef, k, v string) bool {
		return Of(c.World).SetText(e, k, v) == nil
	}, bind.Params("element", "name", "value"), bind.Doc("SetText sets a named string parameter in the owning screen."))
	bind.Func3(m, "SetNumber", func(c *bind.Ctx, e ElementRef, k string, v float32) bool {
		return Of(c.World).SetNumber(e, k, v) == nil
	}, bind.Params("element", "name", "value"), bind.Doc("SetNumber sets a finite float parameter in the owning screen."))
	bind.Func3(m, "SetFlag", func(c *bind.Ctx, e ElementRef, k string, v bool) bool {
		return Of(c.World).SetFlag(e, k, v) == nil
	}, bind.Params("element", "name", "value"), bind.Doc("SetFlag sets a boolean parameter in the owning screen."))
	bind.Func3(m, "Put", func(c *bind.Ctx, e ElementRef, k, label string) bool {
		return Of(c.World).Put(e, k, label)
	}, bind.Params("list", "key", "label"), bind.Doc("Put inserts a choice or replaces the label for an existing key."))
	bind.Func2(m, "Remove", func(c *bind.Ctx, e ElementRef, k string) bool { return Of(c.World).Remove(e, k) }, bind.Params("list", "key"), bind.Doc("Remove deletes one choice by key and cancels a pending pointer selection."))
	bind.Func1(m, "Sort", func(c *bind.Ctx, e ElementRef) bool { return Of(c.World).Sort(e) }, bind.Params("list"), bind.Doc("Sort orders choices by label and key while preserving the selected key."))
	bind.Func2(m, "ApplySettings", func(c *bind.Ctx, e ElementRef, apply bool) bool { return Of(c.World).ApplySettings(e, apply) == nil }, bind.Params("element", "apply"), bind.Doc("ApplySettings commits the screen's draft when apply is true and discards it otherwise."))
}
