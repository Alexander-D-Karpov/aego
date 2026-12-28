//go:build !js

package rewind_test

import (
	"crypto/sha256"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"go.akarpov.ru/aego/core/rewind"
	"go.akarpov.ru/aego/core/rng"
)

func TestPortableStreams(t *testing.T) {
	id := sha256.Sum256([]byte("sample build"))
	a, b := rng.New(1), rng.New(^uint64(0))
	owners := rewind.Owners{"world": a, "particles": b}
	if p := os.Getenv("AEGO_TEST_READ_SNAPSHOT"); p != "" {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		a.Uint64()
		tick, err := owners.Decode(id, data)
		if err != nil || tick != 75 {
			t.Fatal(tick, err)
		}
		x, y := rng.New(1), rng.New(^uint64(0))
		for range tick {
			x.Uint64()
			y.Uint64()
			y.Uint64()
		}
		for range 100 {
			if a.Uint64() != x.Uint64() || b.Uint64() != y.Uint64() {
				t.Fatal("stream divergence")
			}
		}
		b.Reset()
		if b.State() != ^uint64(0) {
			t.Fatal("seed lost")
		}
		return
	}
	for range 75 {
		a.Uint64()
		b.Uint64()
		b.Uint64()
	}
	data, err := owners.Encode(id, 75)
	if err != nil {
		t.Fatal(err)
	}
	other, err := (rewind.Owners{"particles": b, "world": a}).Encode(id, 75)
	if err != nil || !slices.Equal(data, other) {
		t.Fatal("noncanonical encoding", err)
	}
	p := filepath.Join(t.TempDir(), "state")
	if err := os.WriteFile(p, data, 0600); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestPortableStreams$")
	cmd.Env = append(os.Environ(), "AEGO_TEST_READ_SNAPSHOT="+p)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	a.Uint64()
	b.Uint64()
	beforeA, beforeB := *a, *b
	for _, at := range []int{4, len(data) - 1, len(data) - 32 - 16 - 6, len(data) - 32 - 16 - 4} {
		bad := slices.Clone(data)
		bad[at] ^= 1
		if at < len(data)-32 {
			sum := sha256.Sum256(bad[:len(data)-32])
			copy(bad[len(data)-32:], sum[:])
		}
		if _, err := owners.Decode(id, bad); err == nil {
			t.Fatal("accepted malformed data", at)
		}
	}
	if _, err := owners.Decode([32]byte{}, data); err == nil {
		t.Fatal("accepted wrong build")
	}
	if *a != beforeA || *b != beforeB {
		t.Fatal("partial restore")
	}
}
