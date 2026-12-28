package edit

import "go.akarpov.ru/aego/core/trace"

func (h *scriptHost) ScriptProfile() (int, *trace.Calls, bool) {
	return h.profileMode, h.calls, h.last != nil && !h.last.Machine().Busy()
}

func (h *scriptHost) SetScriptProfile(mode int) {
	if h.last == nil || h.last.Machine().Busy() || mode < 0 || mode > 2 {
		return
	}
	if mode == 2 {
		h.calls = trace.NewCalls(8192, nil)
	}
	h.profileMode = mode
	h.bindProfile()
}

func (h *scriptHost) bindProfile() {
	m := h.last.Machine()
	m.Profile = nil
	h.last.SetProfile(h.profileMode != 0)
	if h.profileMode == 2 && h.calls != nil {
		h.calls.Context.Generation = h.prog.ID
		m.Profile = h.calls
	}
}
