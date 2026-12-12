package remote

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type persistedState struct {
	Devices map[string]*DeviceSession `json:"devices"`
}

func defaultStatePath() string {
	dir, err := os.UserCacheDir()
	if err != nil || dir == "" {
		dir = ".cache"
	}
	return filepath.Join(dir, "aego", "remote_art_state.json")
}

// EnablePersistence restores approved devices. Pairing codes belong to a running server.
func (h *Host) EnablePersistence(path string) {
	if path == "" {
		path = defaultStatePath()
	}
	h.mu.Lock()
	h.statePath = path
	h.mu.Unlock()

	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var st persistedState
	if err := json.Unmarshal(raw, &st); err != nil {
		return
	}
	h.mu.Lock()
	toks := make([]string, 0, len(st.Devices))
	for tok := range st.Devices {
		toks = append(toks, tok)
	}
	slices.Sort(toks)

	seenID := make(map[string]bool)
	seenLegacyName := make(map[string]bool)
	changed := false
	for _, tok := range toks {
		dev := st.Devices[tok]
		if dev == nil || tok == "" || dev.Revoked {
			changed = true
			continue
		}
		if dev.DeviceID != "" {
			if seenID[dev.DeviceID] {
				changed = true
				continue
			}
			seenID[dev.DeviceID] = true
		} else {
			base := dev.DeviceName
			if idx := strings.Index(base, " #"); idx > 0 {
				base = base[:idx]
			}
			if seenLegacyName[base] {
				changed = true
				continue
			}
			seenLegacyName[base] = true
		}
		if dev.dedup == nil {
			dev.dedup = newDedupRing()
		}
		if dev.Mode == ModePin {
			dev.Mode = ModeFollow
			dev.PinnedKey = ""
			changed = true
		}
		h.devices[tok] = dev
	}
	h.mu.Unlock()
	if changed {
		go h.saveState()
	}
}

func (h *Host) saveState() {
	h.persistMu.Lock()
	defer h.persistMu.Unlock()
	h.mu.Lock()
	path := h.statePath
	if path == "" {
		h.mu.Unlock()
		return
	}
	st := persistedState{
		Devices: make(map[string]*DeviceSession, len(h.devices)),
	}
	for k, v := range h.devices {
		if v == nil || v.Revoked {
			continue
		}
		cp := *v
		st.Devices[k] = &cp
	}
	h.mu.Unlock()

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".art-devices-*")
	if err != nil {
		return
	}
	defer os.Remove(file.Name())
	_, err = file.Write(raw)
	closeErr := file.Close()
	if err == nil && closeErr == nil {
		_ = os.Rename(file.Name(), path)
	}
}
