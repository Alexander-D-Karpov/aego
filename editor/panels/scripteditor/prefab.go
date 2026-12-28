package scripteditor

import (
	"go.akarpov.ru/aego/editor/core/refs"
	"go.akarpov.ru/aego/project/refs/scriptlinks"
)

func (h *Host) ScriptRevision() (uint64, bool) {
	s := h.lang.Latest()
	if s == nil {
		return 0, false
	}
	return s.Gen, s.Gen == h.ws.Version()
}

func (h *Host) PrefabLinks() []refs.ScriptLink {
	s := h.lang.Latest()
	if s == nil || s.Gen != h.ws.Version() {
		return nil
	}
	return scriptlinks.Collect(s, h.d.PrefabCall)
}
