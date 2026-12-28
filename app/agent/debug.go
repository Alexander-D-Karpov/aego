package agent

import (
	"errors"
	"strconv"

	"go.akarpov.ru/aego/script/debugger"
	"go.akarpov.ru/aego/script/diag"
	"go.akarpov.ru/aego/script/reload"
	"go.akarpov.ru/aego/script/workspace"
)

func (s *Session) liveDebugger() (*debugger.Session, string, error) {
	if host, ok := s.host.(interface {
		ScriptDebugger() (*debugger.Session, string)
	}); ok {
		if d, id := host.ScriptDebugger(); d != nil && id != "" {
			return d, id, nil
		}
	}
	return nil, "", errors.New("open the project in Code and stop at a breakpoint")
}

func (s *Session) scriptPoints(a Args) (*Output, error) {
	name, err := s.scriptRel(a)
	if err != nil {
		return nil, err
	}
	offset, err := a.Int("offset", 0)
	if err != nil {
		return nil, err
	}
	d, _, err := s.liveDebugger()
	if s.host == nil {
		if s.methods == nil || s.methods.binds == nil {
			return nil, errors.New("no script bindings available")
		}
		ws, err := workspace.Open(workspace.Config{Debug: true, Root: s.Project.Root, Module: s.Project.Module, Scripts: s.Project.ScriptsDir(), Bindings: s.methods.binds.Table()})
		if err != nil {
			return nil, err
		}
		gen, ds := ws.Build()
		if diag.HasErrors(ds) || gen == nil {
			return nil, errors.New("cannot list executable statements, run aego check")
		}
		prog := reload.NewProgram(gen.ID, gen.Modules, gen.Hashes)
		d = new(debugger.Session)
		d.Index(gen.ID, prog.Ordered())
	} else if err != nil {
		return nil, err
	}
	if !d.HasSymbols() {
		return nil, errors.New("no script generation loaded")
	}
	page, err := d.Statements(name, offset)
	if err != nil {
		return nil, err
	}
	return &Output{Value: page}, nil
}

func (s *Session) scriptStack(a Args) (*Output, error) {
	d, id, err := s.liveDebugger()
	if err != nil {
		return nil, err
	}
	stack, err := d.Stack()
	if err != nil {
		return nil, err
	}
	return &Output{Value: struct {
		Session string `json:"session"`
		debugger.Stack
	}{id, stack}}, nil
}

func (s *Session) scriptWatch(a Args) (*Output, error) {
	d, id, err := s.liveDebugger()
	if err != nil {
		return nil, err
	}
	if id != a.Str("session") {
		return nil, errors.New("stale debugger session")
	}
	stop, err := strconv.ParseUint(a.Str("stop"), 10, 64)
	if err != nil || stop == 0 || strconv.FormatUint(stop, 10) != a.Str("stop") {
		return nil, errors.New("expected the decimal stop ID from script.stack")
	}
	frame, err := a.Int("frame", 0)
	if err != nil {
		return nil, err
	}
	val, err := d.Watch(stop, frame, a.Str("expression"))
	if err != nil {
		return nil, err
	}
	return &Output{Value: map[string]string{"stop": a.Str("stop"), "value": val}}, nil
}
