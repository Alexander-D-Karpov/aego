package run

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"

	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/script/debugger"
	"go.akarpov.ru/aego/sdk"
)

type debugRequest struct {
	Filter     *debugger.Filter `json:"filter"`
	Session    string           `json:"session"`
	Op         string           `json:"op"`
	Stop       string           `json:"stop"`
	File       string           `json:"file"`
	Line       int              `json:"line"`
	Column     int              `json:"column"`
	Condition  string           `json:"condition"`
	Log        string           `json:"log"`
	Every      uint64           `json:"every,string,omitempty"`
	Expression string           `json:"expression"`
	Frame      int              `json:"frame"`
	Frames     int              `json:"frames"`
	Offset     int              `json:"offset"`
}

type debugRun struct {
	id      string
	game    *App
	session debugger.Session
	ended   bool
	frames  int
	alive   bool
}

type debugReply struct {
	Session string          `json:"session"`
	State   string          `json:"state"`
	Frame   int             `json:"frame"`
	Tick    string          `json:"tick"`
	Stack   *debugger.Stack `json:"stack,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   string          `json:"error,omitempty"`
}

func (d *debugRun) reply(value any, err error) debugReply {
	r := debugReply{Session: d.id, State: "ready", Frame: d.frames, Tick: strconv.FormatUint(d.game.Engine.MainWorld().Time.Tick(), 10), Result: value}
	if d.ended {
		r.State = "ended"
	} else if d.session.Waiting() {
		stack, _ := d.session.Stack()
		r.Stack = &stack
		r.State = "stopped"
	}
	if err != nil {
		r.Result = nil
		r.Error = err.Error()
	}
	return r
}

func (d *debugRun) run(req debugRequest) (any, error) {
	if req.Session != d.id || d.ended {
		return nil, errors.New("inactive or stale debug session")
	}
	s := &d.session
	var stop uint64
	if s.Waiting() {
		stop = s.Stopped().ID
	}
	if stop != 0 && req.Stop != strconv.FormatUint(stop, 10) || stop == 0 && req.Stop != "" {
		return nil, errors.New("stale script stop")
	}
	pos := debugger.Position{File: req.File, Line: req.Line, Column: req.Column}
	switch req.Op {
	case "close":
		d.ended = true
		return nil, nil
	case "filter":
		if req.Filter != nil {
			if err := s.SetFilter(*req.Filter); err != nil {
				return nil, err
			}
		}
		return map[string]any{"filter": s.Filter(), "bound": s.FilterBound()}, nil
	case "points":
		return s.Statements(req.File, req.Offset)
	case "break", "clear":
		if pos.Line < 1 || pos.Column < 0 || len(req.Condition) > 256 || len(req.Log) > 512 {
			return nil, errors.New("invalid breakpoint or condition length")
		}
		if req.Op == "clear" {
			return true, s.ClearAt(pos)
		}
		return s.Put(debugger.Breakpoint{Position: pos, Every: req.Every, Log: req.Log, Condition: req.Condition})
	case "stack":
		return s.Stack()
	case "locals":
		if !s.Waiting() || req.Frame < 0 || req.Frame >= len(s.Stopped().Stack) {
			return nil, errors.New("missing stack frame")
		}
		return s.Stopped().Stack[req.Frame].Variables, nil
	case "children":
		return s.Children(stop, req.Frame, req.Expression, req.Offset, 32)
	case "watch":
		return s.Watch(stop, req.Frame, req.Expression)
	case "cancel-step":
		s.CancelStep()
		return true, nil
	case "logs":
		return s.Log, nil
	}
	n := req.Frames
	if n == 0 {
		n = 120
	}
	if n < 1 || n > 3600 || d.frames+n > 36000 {
		return nil, errors.New("frame budget exceeded")
	}
	cmd, ok := map[string]debugger.Command{"continue": debugger.Continue, "into": debugger.Into, "over": debugger.Over, "out": debugger.Out, "cursor": debugger.ToCursor}[req.Op]
	switch {
	case req.Op == "pause" && !s.Waiting():
		s.Pause()
	case !ok:
		return nil, errors.New("unknown debug operation")
	case s.Waiting():
		if err := s.Resume(stop, cmd, req.Frame, pos); err != nil {
			return nil, err
		}
	case cmd != debugger.Continue:
		return nil, errors.New("step requires a script stop")
	}
	var completed string
	s.OnStepEnd = func(reason string) { completed = reason }
	defer func() { s.OnStepEnd = nil }()
	for range n {
		s.DriveAt(d.game.Scripts.Machine(), d.game.Engine.MainWorld().Time, func() { d.alive = d.game.Engine.Step(d.game.Driver()) })
		if s.Waiting() {
			return s.Stopped().Detail, nil
		}
		d.frames++
		if !d.alive || d.game.Engine.Err() != nil {
			d.ended = true
			return nil, d.game.Engine.Err()
		}
		if completed != "" {
			return completed, nil
		}
	}
	return s.PendingStep(), nil
}

func debugTool(p *project.Project, args []string, in io.Reader, out, diagnostics io.Writer, mods []sdk.Module) int {
	fs := flag.NewFlagSet("debug", flag.ContinueOnError)
	fs.SetOutput(diagnostics)
	scene := fs.String("scene", "", "project-relative scene file")
	fault := fs.Bool("fault", true, "stop on script faults")
	seed := fs.Uint64("seed", 1, "game seed")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	path, err := fixtureScene(p, *scene)
	if err != nil {
		fmt.Fprintln(diagnostics, err)
		return 1
	}
	game, err := Open(p, Config{ScenePath: path, Headless: true, NoProfile: true, FrameTime: 1.0 / 60, Seed: *seed, Logger: log.Nop(), scriptSymbols: true}, mods...)
	if err != nil {
		fmt.Fprintln(diagnostics, err)
		return 1
	}
	defer game.Close()
	if game.Scripts == nil {
		fmt.Fprintln(diagnostics, "script module is unavailable")
		return 1
	}
	d := debugRun{id: rand.Text(), game: game}
	d.session.Bind(game.prog.ID, game.prog.Ordered())
	d.session.BreakOnFault = *fault
	defer d.session.Cancel()
	enc := json.NewEncoder(out)
	if err := enc.Encode(d.reply(nil, nil)); err != nil {
		return 1
	}
	lines := bufio.NewScanner(in)
	for i := 0; lines.Scan(); i++ {
		if i >= 4096 {
			fmt.Fprintln(diagnostics, "debug request limit reached")
			return 2
		}
		var req debugRequest
		var result any
		dec := json.NewDecoder(bytes.NewReader(lines.Bytes()))
		dec.DisallowUnknownFields()
		err := dec.Decode(&req)
		if err == nil && dec.Decode(new(any)) != io.EOF {
			err = errors.New("expected one JSON request")
		}
		if err == nil {
			result, err = d.run(req)
		}
		if err := enc.Encode(d.reply(result, err)); err != nil {
			return 1
		}
		if d.ended {
			return 0
		}
	}
	if err := lines.Err(); err != nil {
		fmt.Fprintln(diagnostics, err)
		return 2
	}
	return 0
}
