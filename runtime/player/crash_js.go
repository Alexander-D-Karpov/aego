//go:build js

package player

import (
	"syscall/js"

	"go.akarpov.ru/aego/core/stats"
	scriptruntime "go.akarpov.ru/aego/script/runtime"
	"go.akarpov.ru/aego/script/vm"
)

func webFault(kind string) {
	defer func() { recover() }()
	if report := js.Global().Get("aegoFault"); report.Type() == js.TypeFunction {
		report.Invoke(kind)
	}
}

func (p *Player) monitorWorkers() {
	p.Engine.Jobs().SetPanicHandler(func(any, []byte) { p.cfg.Diagnostics.Count(stats.WorkerPanic); webFault("worker") })
}

func (p *Player) crash(string, string, any, []byte, string) {
	p.cfg.Diagnostics.Count(stats.Panic)
	webFault("panic")
}
func (p *Player) scriptPanic(string, any, []byte) {
	p.cfg.Diagnostics.Count(stats.Panic)
	webFault("panic")
}
func (p *Player) fault(rep scriptruntime.FaultReport) {
	if rep.Fault == nil {
		return
	}
	if rep.Fault.Code == vm.CodeBudget {
		p.cfg.Diagnostics.Count(stats.ScriptBudget)
	} else {
		p.cfg.Diagnostics.Count(stats.ScriptFault)
	}
	if rep.Fault.Code == vm.CodeNativePanic {
		webFault(rep.Fault.Code)
	}
}
