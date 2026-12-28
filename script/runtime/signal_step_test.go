//go:build !aego_runtime && !aego_try && !aego_playground

package runtime

import (
	"strconv"
	"strings"
	"testing"

	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/script/abi"
	"go.akarpov.ru/aego/script/bind"
	"go.akarpov.ru/aego/script/bytecode"
	"go.akarpov.ru/aego/script/debugger"
	"go.akarpov.ru/aego/script/vm"
)

func TestSignalOrder(t *testing.T) {
	for _, path := range []string{"plain", "callback"} {
		for _, end := range []string{"return", "abort"} {
			t.Run(path+"/"+end, func(t *testing.T) {
				src := debugSignal
				var rt *Runtime
				calls := 0
				if path == "callback" {
					src = strings.Replace(src, "script Reward", "import \"aego/host\"\nscript Reward", 1)
					src = strings.Replace(src, "func Update(dt float) {", "func Update(dt float) {host.Dispatch()}\n func Dispatch(){", 1)
				}
				g, mod := newRigProgram(t, src, 1, true, func(r *bind.Registry) {
					sig := abi.Sig(abi.T(abi.Void))
					if err := r.Table().AddFunc("aego/host", "Dispatch", sig); err != nil {
						t.Fatal(err)
					}
					r.Intrinsic("aego/host", "Dispatch", sig, func(m *vm.Machine, w []vm.Value) error {
						calls++
						owner := rt.ctx.Self
						self, _ := rt.selfOf(owner)
						if fl := m.Invoke(rt.loaded[0].ScriptMethod(0, "Dispatch"), self, nil, owner); fl != nil {
							return fl
						}
						return nil
					})
				})
				rt = g.rt
				defer rt.Close()
				h := attach(g.s, "Source", "game.Reward", schema.PropertyBag{})
				g.run(t)
				d := new(debugger.Session)
				defer d.Cancel()
				d.Bind(1, []*bytecode.Module{mod})
				var lines []int
				for i := 1; i <= 5; i++ {
					off := strings.Index(src, "Order = Order * 10 + "+strconv.Itoa(i))
					line := 1 + strings.Count(src[:off], "\n")
					lines = append(lines, line)
					d.Toggle(debugger.Position{File: "game/main.aes", Line: line})
				}
				order := func() int64 { return g.field(t, h, "game.Reward", "Order").Int() }
				drive := func() { d.Drive(rt.Machine(), g.frame) }
				wantCalls := 0
				if path == "callback" {
					wantCalls = 1
				}
				for i, want := range []int64{0, 1, 12, 123, 1234} {
					drive()
					st := d.Stopped()
					if st == nil || st.Stack[0].Line != lines[i] || order() != want || g.ctx.Frame != 1 || calls != wantCalls {
						t.Fatalf("stop %d, got %+v, order %d calls %d", i, st, order(), calls)
					}
					if path == "callback" && st.Stack[len(st.Stack)-1].Host != "Dispatch" {
						t.Fatal("callback lost")
					}
					for range 3 {
						drive()
					}
					if order() != want || d.Points[i].Hits != 1 || d.Stopped() != st {
						t.Fatal("effect repeated", order(), d.Points)
					}
					if i == 4 && end == "abort" {
						d.Cancel()
						if order() != 1234 || rt.Machine().Busy() || rt.Machine().Probe != nil || rt.emits != 1 || rt.handlers != 2 {
							t.Fatal("cancel", order(), rt.emits, rt.handlers)
						}
						return
					}
					if err := d.Resume(st.ID, debugger.Continue, 0, debugger.Position{}); err != nil {
						t.Fatal(err)
					}
				}
				drive()
				if d.Stopped() != nil || order() != 12345 || rt.emits != 1 || rt.handlers != 2 || g.ctx.Frame != 1 || calls != wantCalls || len(rt.Faults()) != 0 {
					t.Fatal("commit", order(), rt.emits, rt.handlers, rt.Faults())
				}
			})
		}
	}
}
