package audio

import (
	"math/bits"

	"go.akarpov.ru/aego/modules/audio/core/mix"
)

type voiceRelease struct {
	id   mix.VoiceID
	fade float32
	kill bool
}

func (v voiceRelease) send(mx *mix.Mixer) bool {
	if !mx.Live(v.id) {
		return true
	}
	if v.kill {
		return mx.Kill(v.id)
	}
	return mx.Stop(v.id, v.fade)
}

// The module outlives a detached world. Keep at most one release per live mixer slot.
func (m *Module) releaseVoice(id mix.VoiceID, fade float32, kill bool) {
	v := voiceRelease{id: id, fade: fade, kill: kill}
	if v.send(m.mixer) {
		return
	}
	for i, old := range m.releases {
		if old.id.Index == id.Index {
			if !old.kill || old.id != id {
				m.releases[i] = v
			}
			return
		}
	}
	m.releases = append(m.releases, v)
}

func (m *Module) retryReleases() {
	n := 0
	for i, v := range m.releases {
		if !v.send(m.mixer) {
			// The queue is full. Keep the remaining requests in their original order.
			n = copy(m.releases, m.releases[i:])
			break
		}
	}
	m.releases = m.releases[:n]
	for mask := m.resetWorld; mask != 0; mask &= mask - 1 {
		i := bits.TrailingZeros64(mask)
		if !m.mixer.SetBusLayer(i, mix.LayerWorld, 1, OwnerFade) {
			break
		}
		m.resetWorld &^= 1 << i
	}
}
