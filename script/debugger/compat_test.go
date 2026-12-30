//go:build !aego_playground && !aego_try

package debugger

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"testing"

	"go.akarpov.ru/aego/script/bytecode"
	"go.akarpov.ru/aego/script/vm"
)

// The previous player fixture comes from the v0.15.1 compiler with this source and the same host table.
func TestBoundaryProfiles(t *testing.T) {
	const src = header + "func Body(){\n privateValue := 6\n testhost.Mark(privateValue)\n}\nfunc Main(){testhost.Run()}\n"
	old, err := os.ReadFile("testdata/v0.15.1.aesb")
	if err != nil {
		t.Fatal(err)
	}
	debug := compileBoundary(t, src, true)
	plain := compileBoundary(t, src, false)
	raw := bytecode.Encode(debug)
	if !bytes.Equal(raw, bytecode.Encode(plain)) || bytes.Contains(raw, []byte("privateValue")) || bytes.Contains(raw, []byte(src)) {
		t.Fatal("debug data visible in player")
	}
	legacy, err := bytecode.Decode(old)
	if err != nil {
		t.Fatal(err)
	}
	future := bytes.Clone(old)
	future[4]++
	if mod, err := bytecode.Decode(future); !errors.Is(err, bytecode.ErrVersion) || mod != nil {
		t.Fatal("loaded future AESB", err)
	}
	player, err := bytecode.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		program *bytecode.Module
		symbols bool
	}{
		{"debug", debug, true}, {"development", plain, false}, {"release", player, false}, {"legacy", legacy, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			atBoundary(t, func(t *testing.T, callback, abort bool) {
				b := loadBoundary(t, callback, abort, tc.program, 100)
				b.reject = abort
				if b.HasSymbols() != tc.symbols || b.Loaded() != tc.symbols {
					t.Fatal("wrong capabilities", b.HasSymbols(), b.Loaded())
				}
				b.Toggle(Position{b.entry.File, 4, 0})
				if b.Points[0].Bound != tc.symbols {
					t.Fatal("point binding", b.Points)
				}
				b.Toggle(Position{b.entry.File, 4, 0})
				b.run()
				if b.done != 1 || b.calls != b.depth || b.Stopped() != nil || b.m.Busy() || b.m.Probe != nil {
					t.Fatal("unexpected stop or leaked call")
				}
				if abort {
					if b.fault == nil || b.fault.Code != vm.CodeHost || b.score != 0 || b.m.Stats().Faults != 1 {
						t.Fatal(b.fault, b.score)
					}
				} else if b.score != 6 || b.fault != nil {
					t.Fatal("wrong host result", b.score, b.fault)
				}
				t.Log(tc.name, "symbols", b.HasSymbols(), "result", b.score, "fault", b.fault)
			})
		})
	}
}

func TestReleaseBoundaryHost(t *testing.T) {
	program := compileBoundary(t, header+nestedHostSource+"\nfunc Main(){testhost.Run()}\n", false)
	player, err := bytecode.Decode(bytecode.Encode(program))
	if err != nil {
		t.Fatal(err)
	}
	atBoundary(t, func(t *testing.T, callback, abort bool) {
		b := loadBoundary(t, callback, abort, player, 100)
		b.rejectChild = abort
		b.Toggle(Position{b.entry.File, 9, 0})
		if b.HasSymbols() || b.Loaded() || b.Points[0].Bound || b.Active() {
			t.Fatal("release program exposes debugger hooks")
		}
		b.run()
		if b.done != 1 || b.calls != b.depth || b.Stopped() != nil || b.m.Busy() || b.m.Probe != nil {
			t.Fatal("release player suspended or leaked a host call")
		}
		if abort {
			if b.fault == nil || b.fault.Code != vm.CodeHost || b.score != 1 {
				t.Fatal(b.score, b.fault)
			}
		} else if b.fault != nil || b.score != 123 {
			t.Fatal(b.score, b.fault)
		}
		if abort {
			hostObservation(t, "release", callback, "suspend", "no symbols, unbound breakpoint")
		} else {
			hostObservation(t, "release", callback, "nested", "Child returned to Body")
		}
		hostResult(t, b, "release", callback, abort)
	})
}

func hostResult(t *testing.T, b *boundary, profile string, callback, abort bool) {
	t.Helper()
	action := "resume"
	if abort {
		action = "abort"
	}
	hostObservation(t, profile, callback, action, fmt.Sprintf("score=%d returns=%d", b.score, b.done))
}

func hostObservation(t *testing.T, profile string, callback bool, action, detail string) {
	t.Helper()
	path := "direct"
	if callback {
		path = "nested"
	}
	t.Logf("callback %s/%s/%s %s", profile, path, action, detail)
}
