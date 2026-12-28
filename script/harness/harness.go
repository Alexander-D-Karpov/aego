package harness

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"go.akarpov.ru/aego/core/rng"
	"go.akarpov.ru/aego/script/bind"
	"go.akarpov.ru/aego/script/vm"
	"go.akarpov.ru/aego/script/workspace"
)

type Options struct {
	VM      vm.Options
	Filter  string
	File    string
	Case    string
	Seed    uint64
	Variant string
}

type Result struct {
	Package string
	Name    string
	File    string
	Line    int
	Seed    uint64 `json:",string"`
	Fault   *vm.Fault
	Elapsed time.Duration
}

type Report struct {
	Seed    uint64 `json:",string"`
	Variant string
	Results []Result
	Passed  int
	Failed  int
	Elapsed time.Duration
}

func IsTestFunc(f *vm.Func) bool {
	if f.Script >= 0 || f.Coroutine || f.Params != 0 || f.Results != 0 || !workspace.IsTest(f.File) {
		return false
	}
	return workspace.IsTestName(f.Name)
}

var ErrNoTests = errors.New("no tests matched the selection")

// A case's random stream depends only on its stable identity and run inputs.
func CaseSeed(seed uint64, pkg, name, variant string) uint64 {
	b := binary.LittleEndian.AppendUint64([]byte("aego.test/v1"), seed)
	for _, part := range []string{pkg, name, variant} {
		b = binary.LittleEndian.AppendUint64(b, uint64(len(part)))
		b = append(b, part...)
	}
	digest := sha256.Sum256(b)
	return max(1, binary.LittleEndian.Uint64(digest[:]))
}

func load(g *workspace.Generation, reg *bind.Registry, pkgs []string, opt vm.Options) (*vm.Machine, []*vm.Module, error) {
	m := vm.New(opt)
	mods := make([]*vm.Module, 0, len(pkgs))
	for _, p := range pkgs {
		lm, err := m.Load(g.Modules[p], reg.Resolve)
		if err != nil {
			return nil, nil, err
		}
		mods = append(mods, lm)
	}
	if err := vm.Link(mods); err != nil {
		return nil, nil, err
	}
	return m, mods, nil
}

func Run(g *workspace.Generation, reg *bind.Registry, ctx *bind.Ctx, opt Options) (*Report, error) {
	if opt.VM.Budget == 0 {
		opt.VM.Budget = 10_000_000
	}
	start := time.Now()
	pkgs := make([]string, 0, len(g.Modules))
	for p := range g.Modules {
		pkgs = append(pkgs, p)
	}
	sort.Strings(pkgs)
	m, modules, err := load(g, reg, pkgs, opt.VM)
	if err != nil {
		return nil, err
	}
	rep := &Report{Seed: opt.Seed, Variant: opt.Variant}
	for i, lm := range modules {
		for j, f := range lm.Funcs {
			if !IsTestFunc(f) || !strings.Contains(f.Name, opt.Filter) || opt.File != "" && f.File != opt.File || opt.Case != "" && lm.Package+"."+f.Name != opt.Case {
				continue
			}
			t0 := time.Now()
			fn := f
			if len(rep.Results) > 0 {
				var fresh []*vm.Module
				m, fresh, err = load(g, reg, pkgs, opt.VM)
				if err != nil {
					return nil, err
				}
				fn = fresh[i].Funcs[j]
			}
			seed := CaseSeed(opt.Seed, lm.Package, f.Name, opt.Variant)
			env := &bind.Ctx{Random: rng.New(seed)}
			if ctx != nil {
				env.Log, env.Frame, env.Dt, env.Fixed, env.Elapsed = ctx.Log, ctx.Frame, ctx.Dt, ctx.Fixed, ctx.Elapsed
			}
			m.Env = env
			_, fl := m.Call(fn, nil, nil)
			rep.Results = append(rep.Results, Result{Package: lm.Package, Name: f.Name, File: f.File, Line: lm.Source().Functions[j].Line(0), Seed: seed, Fault: fl, Elapsed: time.Since(t0)})
			if fl == nil {
				rep.Passed++
			} else {
				rep.Failed++
			}
		}
	}
	if len(rep.Results) == 0 {
		return nil, ErrNoTests
	}
	rep.Elapsed = time.Since(start)
	return rep, nil
}

func (r *Report) Print(w io.Writer, verbose bool) {
	var b strings.Builder
	for _, t := range r.Results {
		switch {
		case t.Fault != nil:
			fmt.Fprintf(&b, "--- FAIL: %s.%s (%.3fs)\n", t.Package, t.Name, t.Elapsed.Seconds())
			where := ""
			if len(t.Fault.Stack) > 0 {
				top := t.Fault.Stack[0]
				where = fmt.Sprintf("%s:%d: ", top.File, top.Line)
			}
			fmt.Fprintf(&b, "    %s%s [%s]\n", where, t.Fault.Message, t.Fault.Code)
			for _, fr := range t.Fault.Stack[min(1, len(t.Fault.Stack)):] {
				fmt.Fprintf(&b, "        %s %s:%d\n", fr.Function, fr.File, fr.Line)
			}
		case verbose:
			fmt.Fprintf(&b, "--- PASS: %s.%s (%.3fs)\n", t.Package, t.Name, t.Elapsed.Seconds())
		}
	}
	if r.Failed > 0 {
		fmt.Fprintf(&b, "FAIL\t%d passed, %d failed (%.3fs)\n", r.Passed, r.Failed, r.Elapsed.Seconds())
	} else {
		fmt.Fprintf(&b, "ok\t%d tests (%.3fs)\n", r.Passed, r.Elapsed.Seconds())
	}
	io.WriteString(w, b.String())
}
