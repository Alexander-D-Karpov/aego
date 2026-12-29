package ids

import "encoding/hex"

// ContentSet distinguishes save-compatible releases from the exact packages used by a replay.
type ContentSet struct {
	Compatibility string
	Generation    string
}

func (s ContentSet) Valid() bool {
	for _, id := range []string{s.Compatibility, s.Generation} {
		if len(id) != 64 {
			return false
		}
		var raw [32]byte
		if _, err := hex.Decode(raw[:], []byte(id)); err != nil || hex.EncodeToString(raw[:]) != id {
			return false
		}
	}
	return true
}
