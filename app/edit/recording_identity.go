package edit

import (
	"errors"

	"go.akarpov.ru/aego/core/rewind"
	"go.akarpov.ru/aego/script/bytecode"
)

// RecordingProgram includes function bodies. Interface hashes alone miss implementation edits.
func (h *scriptHost) RecordingProgram() ([32]byte, error) {
	g := h.ws.Committed()
	if g == nil || len(g.Failed) != 0 || h.Errors() != 0 || h.last != nil && h.prog.ID != g.ID {
		return [32]byte{}, errors.New("reload scripts before using Play recordings")
	}
	digest := rewind.NewHasher()
	digest.Bytes(g.ABIHash[:])
	if h.modules != nil {
		for _, m := range h.modules.Modules {
			digest.String(m.ID)
			digest.String(m.Version)
		}
	}
	for _, m := range h.next().Ordered() {
		digest.Bytes(bytecode.Encode(m))
	}
	return digest.Sum(), nil
}
