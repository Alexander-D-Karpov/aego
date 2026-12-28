//go:build aego_scriptdebug || (!aego_runtime && !aego_try && !aego_playground)

package player

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/script/bytecode"
	"go.akarpov.ru/aego/script/vm"
)

func scriptDecoder(profile string, step bool) (decoder, error) {
	if profile == bundle.Debug {
		return bytecode.DecodeDebug, nil
	}
	if step {
		return nil, errors.New("--script-step requires a Debug export")
	}
	return bytecode.Decode, nil
}

func stepFlag(fs *flag.FlagSet) *bool {
	return fs.Bool("script-step", false, "step script statements on standard input (headless Debug builds only)")
}

func attachSteps(p *Player) {
	p.Scripts.Machine().Probe = consoleSteps(os.Stdin, os.Stderr)
}

func consoleSteps(input io.Reader, output io.Writer) vm.Probe {
	scan := bufio.NewScanner(input)
	scan.Buffer(make([]byte, 128), 1024)
	return func(m *vm.Machine, f *bytecode.Function, pc int, fault *vm.Fault) {
		point, ok := f.Symbols.At(pc)
		if !ok || point.PC != pc || fault != nil {
			return
		}
		fmt.Fprintf(output, "%s:%d:%d %s [Enter: step, stack, continue]\n", f.File, point.Line, point.Column, f.Name)
		for scan.Scan() {
			switch strings.TrimSpace(scan.Text()) {
			case "", "step":
				return
			case "stack":
				for i := 0; i < m.Depth(); i++ {
					if s, ok := m.Site(i, pc); ok {
						fmt.Fprintf(output, "#%d %s:%d %s\n", i, s.File, s.Line, s.Function)
					}
				}
			case "continue":
				m.Probe = nil
				return
			default:
				fmt.Fprintln(output, "Enter: step, stack, continue")
			}
		}
		m.Probe = nil
	}
}
