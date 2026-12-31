package run

import (
	"strings"

	"go.akarpov.ru/aego/app/crash"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/scene/sceneio"
	scriptruntime "go.akarpov.ru/aego/script/runtime"
	"go.akarpov.ru/aego/script/vm"
)

func (a *App) moduleIDs() string {
	var out []string
	for _, m := range a.Modules.Modules {
		out = append(out, m.ID)
	}
	return strings.Join(out, ",")
}

func (a *App) crash(kind, where string, rec any, stack []byte, script string) {
	defer func() { recover() }()
	b := crash.Bundle{
		Root: a.Project.Root, Kind: kind, Where: where, Panic: rec, Stack: stack, Script: script,
		Trace: a.Engine.Trace(), Log: a.ring,
		Info: [][2]string{{"project", a.Project.Name}, {"gpu", a.Engine.Caps().Renderer}, {"modules", a.moduleIDs()}},
	}
	if w := a.Engine.MainWorld(); w != nil {
		b.Events = w.Recorder
	}
	if a.Scene != nil {
		b.Names = a.Scene.Label
		if a.crashScene {
			b.Scene = sceneio.Save(a.Scene)
		}
	}
	dir, err := crash.Write(b)
	if err != nil {
		a.log.Error("cannot write the crash bundle", log.F("err", err.Error()))
		return
	}
	a.log.Error("crash bundle written", log.F("dir", dir), log.F("where", where))
}

func (a *App) scriptPanic(boundary string, v any, stack []byte) {
	a.crash("panic", boundary, v, stack, "")
}

func (a *App) fault(rep scriptruntime.FaultReport) {
	if rep.Fault != nil && rep.Fault.Code == vm.CodeNativePanic {
		a.crash("fault", rep.Type, rep.Fault.Message, []byte(rep.Fault.Detail), rep.Fault.Trace())
	}
}
