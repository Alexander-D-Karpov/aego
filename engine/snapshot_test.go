package engine

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"os"
	"strings"
	"testing"

	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/core/rewind"
	"go.akarpov.ru/aego/core/rng"
	"go.akarpov.ru/aego/platform/headless"
)

type sampleStream struct {
	*rng.Source
	corrupt bool
}

func (s sampleStream) Hash(h *rewind.Hasher)         { h.U64(s.State()) }
func (s sampleStream) Capture(rewind.Key) rewind.Key { panic("should use portable codec") }
func (s sampleStream) Restore(rewind.Key)            { panic("should use portable codec") }
func (s sampleStream) AfterRestore() {
	if s.corrupt {
		s.Uint64()
	}
}

func testSnapshotWorld(corrupt bool) *World {
	w := NewWorld("test")
	w.Random = rng.New(73)
	w.SetService("second", sampleStream{rng.New(123), corrupt})
	w.SetView("ui", new(int))
	return w
}

func simulateSnapshot(w *World, n int) {
	secondary, _ := ServiceOf[sampleStream](w, "second")
	for range n {
		plan := w.Time.Begin(1.0 / 48)
		for range plan.Steps {
			w.Time.BeginTick()
			w.Random.Uint64()
			secondary.Uint64()
		}
		w.Time.FinishTicks(plan.Steps)
	}
}

func TestSnapshotStaging(t *testing.T) {
	id := sha256.Sum256([]byte("project + assets + program"))
	live := testSnapshotWorld(false)
	simulateSnapshot(live, 30)
	b, err := live.CaptureWorld(id)
	if err != nil {
		t.Fatal(err)
	}
	simulateSnapshot(live, 50)
	before, _ := live.StateDigest(rewind.NewHasher(), nil)
	corrupt := false
	created, disposed := 0, 0
	makeCandidate := func() (*World, func(), error) {
		created++
		return testSnapshotWorld(corrupt), func() { disposed++ }, nil
	}
	bad := bytes.Clone(b)
	bad[len(bad)-1] ^= 1
	malformed := bytes.Clone(b)
	payload := malformed[len(worldSnapshotVersion)+32:]
	data := payload[:len(payload)-32]
	data[len("AERW\x01")+42] = 255
	sum := sha256.Sum256(data)
	copy(payload[len(data):], sum[:])
	for _, data := range [][]byte{nil, bad, malformed, b[:len(b)/2]} {
		if _, _, err := RestoreWorld(id, data, makeCandidate); err == nil || created != 0 {
			t.Fatal(err, created)
		}
	}
	if _, _, err := RestoreWorld([32]byte{1}, b, makeCandidate); err == nil || created != 0 {
		t.Fatal("wrong project")
	}
	corrupt = true
	if _, _, err := RestoreWorld(id, b, makeCandidate); err == nil || disposed != 1 {
		t.Fatal("accepted corrupt state", err, disposed)
	}
	corrupt = false
	candidate, release, err := RestoreWorld(id, b, makeCandidate)
	if err != nil || candidate.Time.Frame() != 30 || disposed != 1 {
		t.Fatal(err, disposed)
	}
	defer release()
	simulateSnapshot(candidate, 50)
	restored, _ := candidate.StateDigest(rewind.NewHasher(), nil)
	after, _ := live.StateDigest(rewind.NewHasher(), nil)
	if before != after || restored != before {
		t.Fatal("continuation changed")
	}
	live.SetService("pending", new(int))
	if _, err := live.CaptureWorld(id); err == nil || !strings.Contains(err.Error(), "pending") {
		t.Fatal("accepted missing codec", err)
	}
}

func TestSnapshotRejectsDuringTick(t *testing.T) {
	e, err := NewBuilder(Config{Headless: true, ResRoot: t.TempDir(), UserRoot: t.TempDir(), AppID: "snapshot"}).WithLogger(log.Nop()).WithPlatform(headless.New(headless.Options{})).Build()
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	w := testSnapshotWorld(false)
	id := [32]byte{1}
	visited := 0
	w.AfterFixed = func() {
		visited++
		if _, err := w.CaptureWorld(id); !errors.Is(err, ErrSnapshotBusy) {
			t.Fatal("accepted partial state", err)
		}
	}
	e.TickWorld(w, ScopeEditor, 1.0/30)
	if visited != 2 {
		t.Fatal(visited)
	}
	if _, err := w.CaptureWorld(id); err != nil {
		t.Fatal(err)
	}
}

type fixedIdentity struct{ rewind.Keyframer }

func TestSnapshotCodecLifecycle(t *testing.T) {
	w := testSnapshotWorld(false)
	stream := sampleStream{rng.New(99), false}
	w.SetService("scripted", fixedIdentity{stream})
	w.SetService("missing", 0)
	if w.SetSnapshotCodec("ui", stream) == nil || w.SetSnapshotCodec("absent", stream) == nil || w.SetSnapshotCodec("missing", stream) == nil {
		t.Fatal("bad registration")
	}
	w.RemoveService("missing")
	if err := w.SetSnapshotCodec("scripted", stream); err != nil {
		t.Fatal(err)
	}
	if w.SetSnapshotCodec("scripted", stream) == nil {
		t.Fatal("duplicate codec")
	}
	key := sha256.Sum256([]byte("lifecycle"))
	if _, err := w.CaptureWorld(key); err != nil {
		t.Fatal(err)
	}
	w.SetService("scripted", fixedIdentity{stream})
	if _, err := w.CaptureWorld(key); err == nil || !strings.Contains(err.Error(), "scripted") {
		t.Fatal("reused previous codec", err)
	}
	w.SetView("scripted", stream)
	if len(w.SnapshotCoverage()) != 3 {
		t.Fatal("included service view")
	}
}

func TestSnapshotRequiresExactPackages(t *testing.T) {
	id := sha256.Sum256([]byte("same project"))
	v1 := ids.ContentSet{Compatibility: strings.Repeat("a", 64), Generation: strings.Repeat("b", 64)}
	v2 := v1
	v2.Generation = strings.Repeat("c", 64)
	w := testSnapshotWorld(false)
	legacy, err := w.CaptureWorld(id)
	if err != nil {
		t.Fatal(err)
	}
	w.SetView(ContentSetID, v1)
	simulateSnapshot(w, 5)
	data, err := w.CaptureWorld(id)
	if err != nil {
		t.Fatal(err)
	}
	check := func(src []byte, set ids.ContentSet, wantCreate, wantOK bool) {
		t.Helper()
		candidate := testSnapshotWorld(false)
		candidate.SetView(ContentSetID, set)
		created, disposed := false, false
		got, release, err := RestoreWorld(id, src, func() (*World, func(), error) {
			created = true
			return candidate, func() { disposed = true }, nil
		})
		if created != wantCreate || (err == nil) != wantOK || disposed != (created && !wantOK) {
			t.Fatal(created, disposed, err)
		}
		if wantOK {
			if got.Time.Tick() != w.Time.Tick() {
				t.Fatal("wrong tick")
			}
			release()
		} else if got != nil || release != nil || candidate.Time.Tick() != 0 {
			t.Fatal("incompatible snapshot mutated candidate")
		}
	}
	check(data, v1, true, true)
	check(data, v2, true, false)
	check(data, ids.ContentSet{}, true, false)
	check(legacy, v1, true, false)
	pos := len(packagedSnapshotVersion) + 32
	check(data[:pos+31], v1, false, false)
	data[pos] ^= 1
	check(data, v1, false, false)
}

func TestWorldSnapshotFormats(t *testing.T) {
	id := sha256.Sum256([]byte("same project"))
	old, err := os.ReadFile("testdata/world-v1.aews")
	if err != nil {
		t.Fatal(err)
	}
	w := testSnapshotWorld(false)
	simulateSnapshot(w, 5)
	set := ids.ContentSet{Compatibility: strings.Repeat("a", 64), Generation: strings.Repeat("b", 64)}
	w.SetView(ContentSetID, set)
	current, err := w.CaptureWorld(id)
	if err != nil || !bytes.HasPrefix(current, []byte(packagedSnapshotVersion)) {
		t.Fatal("capture", err)
	}
	unknown, damaged := bytes.Clone(current), bytes.Clone(current)
	unknown[4] = 99
	damaged[len(damaged)-1] ^= 1
	for _, tc := range []struct {
		name string
		src  []byte
		code errs.Code
	}{
		{"legacy", old, ""}, {"current", current, ""},
		{"unknown", unknown, errs.FormatVersion}, {"damaged", damaged, errs.FormatInvalid},
	} {
		created := false
		got, release, err := RestoreWorld(id, tc.src, func() (*World, func(), error) {
			created = true
			candidate := testSnapshotWorld(false)
			if tc.name != "legacy" {
				candidate.SetView(ContentSetID, set)
			}
			return candidate, func() {}, nil
		})
		if tc.code == "" {
			if err != nil || got == nil || got.Time.Tick() != w.Time.Tick() || got.Random.State() != w.Random.State() {
				t.Fatalf("%s: %v", tc.name, err)
			}
			release()
		} else if created || got != nil || release != nil || errs.CodeOf(err) != tc.code {
			t.Fatalf("%s: created=%v, err=%v", tc.name, created, err)
		}
		t.Logf("format snapshot/%s checked", tc.name)
	}
}
