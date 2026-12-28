package edit

import (
	"encoding/hex"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/app/crash"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/core/stats"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/sceneio"
	"go.akarpov.ru/aego/script/runtime"
	"go.akarpov.ru/aego/script/vm"
)

func scriptStack(f *vm.Fault) string {
	var b strings.Builder
	for _, fr := range f.Stack {
		b.WriteString(fr.File + ":" + strconv.Itoa(fr.Line) + " " + fr.Function)
		if fr.SourceHash != ([32]byte{}) {
			b.WriteString("\t" + hex.EncodeToString(fr.SourceHash[:]) + "\t" + strconv.Itoa(max(fr.Column, 1)))
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func names(s *scene.Scene) func(ids.NodeID) string {
	return func(id ids.NodeID) string {
		if h := s.Handle(id); !h.IsZero() && s.IsAlive(h) {
			return s.Path(h)
		}
		return id.String()[:8]
	}
}

func (s *Session) moduleIDs() string {
	var out []string
	for _, m := range s.Modules.Modules {
		out = append(out, m.ID)
	}
	return strings.Join(out, ",")
}

func (s *Session) crash(kind, where string, rec any, stack []byte, script string) {
	defer func() {
		if recover() != nil {
			_, _ = crash.Write(crash.Bundle{Root: s.Project.Root, Kind: kind, Where: where, Panic: rec, Stack: stack, Script: script, Omitted: []string{"editor context unavailable"}})
		}
	}()
	if kind == "spike" {
		s.Metrics.Count(stats.FrameSpike)
	} else {
		s.Metrics.Count(stats.Panic)
	}
	b := crash.Bundle{
		Root: s.Project.Root, Kind: kind, Where: where, Panic: rec, Stack: stack, Script: script,
		Trace: s.Engine.Trace(), Log: s.ring,
		Info: [][2]string{{"project", s.Project.Name}, {"gpu", s.Engine.Caps().Renderer}, {"modules", s.moduleIDs()}},
	}
	if kind == "fault" {
		b.Code = vm.CodeNativePanic
	}
	var ctx *context.Editor
	if s.App != nil {
		ctx = s.App.Context()
	}
	if ctx != nil {
		ctx.Docs.WriteRecovery()
		if pc := s.App.Play(); pc != nil && pc.World() != nil {
			b.Recording = pc.SavedRecording()
			b.Events = pc.Recorder()
			if sc := pc.Scene(); sc != nil {
				b.Names = names(sc)
				if s.crashScene {
					b.Scene = sceneio.Save(sc)
				}
			}
		}
	}
	dir, err := crash.Write(b)
	if err != nil {
		s.log.Error("cannot write the crash bundle", log.F("err", err.Error()))
		return
	}
	s.log.Error("crash bundle written", log.F("dir", dir), log.F("where", where))
	if ctx != nil {
		ctx.Notify(context.LevelError, "Crash report saved to "+dir)
	}
}

func (s *Session) scriptPanic(boundary string, v any, stack []byte) {
	s.crash("panic", boundary, v, stack, "")
}

func (s *Session) fault(rep runtime.FaultReport) {
	if rep.Fault == nil {
		return
	}
	if rep.Fault.Code == vm.CodeNativePanic {
		s.crash("fault", rep.Type, rep.Fault.Message, []byte(rep.Fault.Detail), scriptStack(rep.Fault))
		return
	}
	kind := "script"
	if rep.Fault.Code == vm.CodeBudget {
		kind = "budget"
		s.Metrics.Count(stats.ScriptBudget)
	} else {
		s.Metrics.Count(stats.ScriptFault)
	}
	b := crash.Bundle{Root: s.Project.Root, Kind: kind, Where: rep.Type, Code: rep.Fault.Code, Panic: rep.Fault.Message, Script: scriptStack(rep.Fault)}
	if s.App != nil && s.App.Play() != nil {
		b.Recording = s.App.Play().SavedRecording()
	}
	_, err := crash.Write(b)
	if err != nil {
		s.log.Warn("cannot write the script report", log.F("err", err.Error()))
	}
}

func (s *Session) spike() {
	if s.spikeMs <= 0 {
		return
	}
	ms := s.Engine.Stats().FrameTime * 1000
	now := s.Engine.Platform().Now()
	if ms < s.spikeMs || now-s.lastSpike < 10 {
		return
	}
	s.lastSpike = now
	s.crash("spike", strconv.FormatFloat(ms, 'f', 1, 64)+" ms frame", nil, nil, "")
}
