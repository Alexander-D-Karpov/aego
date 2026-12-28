package engine

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.akarpov.ru/aego/core/rewind"
)

// SnapshotOwner lists registered capabilities. A codec may still reject the current state.
type SnapshotOwner struct {
	ID           string
	HasHash      bool
	CodecVersion uint16
}

// SetSnapshotCodec ties an explicit codec to the current service. Replacing the service drops it.
func (w *World) SetSnapshotCodec(id string, codec rewind.Portable) error {
	if w == nil || id == "" || codec == nil || codec.SnapshotVersion() == 0 || w.views[id] {
		return errors.New("invalid snapshot owner or codec")
	}
	if w.executing != 0 {
		return ErrSnapshotBusy
	}
	for i := range w.services {
		e := &w.services[i]
		if e.id == id {
			if _, ok := rewind.Of(e.value); !ok {
				return fmt.Errorf("snapshot owner %q has no state hash", id)
			}
			if e.codec != nil {
				return fmt.Errorf("snapshot owner %q already has an explicit codec", id)
			}
			e.codec = codec
			return nil
		}
	}
	return fmt.Errorf("missing snapshot owner %q", id)
}

func (w *World) snapshotServices(fn func(SnapshotOwner, rewind.Portable)) {
	for _, s := range w.services {
		if w.views[s.id] {
			continue
		}
		entry, codec := snapshotService(s.id, s.value)
		if s.codec != nil {
			codec = s.codec
			entry.CodecVersion = codec.SnapshotVersion()
		}
		fn(entry, codec)
	}
}

func snapshotService(id string, v any) (SnapshotOwner, rewind.Portable) {
	key, hashed := rewind.Of(v)
	codec, ok := v.(rewind.Portable)
	if !ok && hashed {
		codec, _ = key.(rewind.Portable)
	}
	owner := SnapshotOwner{ID: "service/" + id, HasHash: hashed}
	if codec != nil {
		owner.CodecVersion = codec.SnapshotVersion()
	}
	return owner, codec
}

// SnapshotCoverage excludes service views and never serializes game data.
func (w *World) SnapshotCoverage() []SnapshotOwner {
	if w == nil {
		return nil
	}
	entries := []SnapshotOwner{{ID: "clock", HasHash: w.Time != nil}, {ID: "rng", HasHash: w.Random != nil}}
	if w.Time != nil {
		entries[0].CodecVersion = w.Time.SnapshotVersion()
	}
	if w.Random != nil {
		entries[1].CodecVersion = w.Random.SnapshotVersion()
	}
	w.snapshotServices(func(owner SnapshotOwner, _ rewind.Portable) {
		entries = append(entries, owner)
	})
	slices.SortFunc(entries[2:], func(a, b SnapshotOwner) int { return strings.Compare(a.ID, b.ID) })
	return entries
}

var ErrSnapshotBusy = errors.New("snapshot requires a completed simulation frame")

// A snapshot uses a fresh world with the same services and immutable project assets.
func (w *World) snapshotOwners() (rewind.Owners, error) {
	if w == nil || w.Time == nil || w.Random == nil {
		return nil, errors.New("snapshot requires world clock and RNG")
	}
	if w.executing != 0 {
		return nil, ErrSnapshotBusy
	}
	owners := rewind.Owners{"clock": w.Time, "rng": w.Random}
	var unsupported []string
	w.snapshotServices(func(entry SnapshotOwner, codec rewind.Portable) {
		id := strings.TrimPrefix(entry.ID, "service/")
		if id == "" || !entry.HasHash || entry.CodecVersion == 0 {
			unsupported = append(unsupported, id)
			return
		}
		owners[entry.ID] = codec
	})
	if len(unsupported) > 0 {
		slices.Sort(unsupported)
		return nil, fmt.Errorf("snapshot requires a codec and state hash for %s", strings.Join(unsupported, ", "))
	}
	return owners, nil
}

const worldSnapshotVersion = "AEWS\x01"

// CaptureWorld binds the expected digest to the caller's program, settings and content fingerprint.
func (w *World) CaptureWorld(identity [32]byte) ([]byte, error) {
	if identity == ([32]byte{}) {
		return nil, errors.New("snapshot requires a project fingerprint")
	}
	owners, err := w.snapshotOwners()
	if err != nil {
		return nil, err
	}
	expected, _ := w.StateDigest(rewind.NewHasher(), nil)
	key := snapshotIdentity(identity, expected)
	data, err := owners.Encode(key, w.Time.Tick())
	if err != nil {
		return nil, err
	}
	header := make([]byte, 0, len(worldSnapshotVersion)+len(expected)+len(data))
	header = append(header, worldSnapshotVersion...)
	header = append(header, expected[:]...)
	return append(header, data...), nil
}

func snapshotIdentity(identity, digest [32]byte) [32]byte {
	h := sha256.New()
	h.Write([]byte(worldSnapshotVersion))
	h.Write(identity[:])
	h.Write(digest[:])
	return [32]byte(h.Sum(nil))
}

// RestoreWorld prepares an unpublished candidate. Dispose runs on failure and transfers to the caller on success.
func RestoreWorld(identity [32]byte, data []byte, create func() (*World, func(), error)) (*World, func(), error) {
	const n = len(worldSnapshotVersion)
	if identity == ([32]byte{}) || len(data) < n+32 || string(data[:n]) != worldSnapshotVersion || create == nil {
		return nil, nil, errors.New("invalid world snapshot header or project")
	}
	expected := [32]byte(data[n : n+32])
	key := snapshotIdentity(identity, expected)
	payload := data[n+32:]
	if err := rewind.ValidateSnapshot(key, payload); err != nil {
		return nil, nil, err
	}
	w, dispose, err := create()
	ready := false
	defer func() {
		if !ready && dispose != nil {
			dispose()
		}
	}()
	if err != nil {
		return nil, nil, err
	}
	owners, err := w.snapshotOwners()
	if err != nil {
		return nil, nil, err
	}
	tick, err := owners.Decode(key, payload)
	if err != nil {
		return nil, nil, err
	}
	sum, _ := w.StateDigest(rewind.NewHasher(), nil)
	if sum != expected || tick != w.Time.Tick() {
		return nil, nil, errors.New("restored world differs from the recorded state")
	}
	ready = true
	return w, dispose, nil
}
