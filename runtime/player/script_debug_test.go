//go:build aego_scriptdebug || (!aego_runtime && !aego_try && !aego_playground)

package player

import (
	"bytes"
	"flag"
	"strings"
	"testing"

	"go.akarpov.ru/aego/runtime/bundle"
	bc "go.akarpov.ru/aego/script/bytecode"
	"go.akarpov.ru/aego/script/vm"
)

func TestLocalScriptSteps(t *testing.T) {
	fs := flag.NewFlagSet("game", flag.ContinueOnError)
	step := stepFlag(fs)
	if err := fs.Parse([]string{"--script-step"}); err != nil || !*step {
		t.Fatal(err)
	}
	if _, err := scriptDecoder(bundle.Release, true); err == nil {
		t.Fatal("release accepts debugger")
	}
	mod := bc.NewModule("room")
	mod.Functions = []bc.Function{{
		Name: "Run", File: "scripts/room.aes", Registers: 1, Script: -1,
		Code: []bc.Instr{bc.ABC(bc.NOP, 0, 0, 0), bc.ABC(bc.RET, 0, 0, 0)},
		Symbols: &bc.Symbols{Source: &bc.DebugSource{}, Points: []bc.Point{
			{PC: 0, EndPC: 1, Line: 4, Column: 3, EndLine: 4, EndColumn: 7},
			{PC: 1, EndPC: 2, Line: 4, Column: 9, EndLine: 4, EndColumn: 12},
		}},
	}}
	raw, err := bc.EncodeDebug(mod)
	if err != nil {
		t.Fatal(err)
	}
	decode, err := scriptDecoder(bundle.Debug, true)
	if err != nil {
		t.Fatal(err)
	}
	image, err := decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	m := vm.New(vm.Options{Budget: 1024})
	live, err := m.Load(image, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{"stack\n\ncontinue\n", ""} {
		var out bytes.Buffer
		m.Probe = consoleSteps(strings.NewReader(input), &out)
		if _, fault := m.Call(live.Func("Run"), nil, nil); fault != nil {
			t.Fatal(fault)
		}
		trace := out.String()
		if !strings.Contains(trace, "scripts/room.aes:4:3") || m.Probe != nil {
			t.Fatal(trace)
		}
		if strings.Contains(trace, "#0 scripts/room.aes:4 Run") != (input != "") || strings.Contains(trace, "scripts/room.aes:4:9") != (input != "") {
			t.Fatal(trace)
		}
	}
}
