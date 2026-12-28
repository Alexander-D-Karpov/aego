package run

import (
	"errors"
	"strings"

	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/project/diagnostics/summary"
	"go.akarpov.ru/aego/script/debugger"
	"go.akarpov.ru/aego/sdk"
)

func scenarioFileID(file string) (string, error) {
	name, ok := strings.CutPrefix(file, "tests/scenarios/")
	id, valid := strings.CutSuffix(name, ".scenario.json")
	if !ok || !valid || !scenarioID.MatchString(id) {
		return "", errors.New("expected a single scenario file")
	}
	return id, nil
}

type scenarioDebug struct {
	session *debugger.Session
	yield   func() bool
}

// DebugScenario yields on a breakpoint and between frames on the editor thread.
func DebugScenario(p *project.Project, file string, report *summary.Scenario, tape []byte, s *debugger.Session, yield func() bool, mods ...sdk.Module) (*TestSuite, error) {
	id, err := scenarioFileID(file)
	if err != nil {
		return nil, err
	}
	if s == nil || yield == nil || s.Running || s.Stopped() != nil {
		return nil, errors.New("debugger unavailable")
	}
	if report != nil && (report.ID != id || len(tape) == 0) {
		return nil, errors.New("wrong recording for this scenario")
	}
	suite := &TestSuite{Version: 1}
	suite.addScenario(playScenario(p, id, 3600, scenarioOptions{debug: &scenarioDebug{s, yield}, replay: report, recording: tape}, mods...))
	return suite, nil
}

func (d *scenarioDebug) attach(a *App) error {
	if a.Scripts == nil {
		return errors.New("script module is unavailable")
	}
	s := d.session
	s.Bind(a.prog.ID, a.prog.Ordered())
	s.Running = true
	if s.FilterBound() {
		return nil
	}
	for _, point := range s.Points {
		if point.Bound && !point.Disabled {
			return nil
		}
	}
	s.Pause()
	return nil
}

func (d *scenarioDebug) close() {
	d.session.Cancel()
	d.session.Running = false
}

func (d *scenarioDebug) frame(a *App, tick func() error) error {
	var err error
	for {
		d.session.DriveAt(a.Scripts.Machine(), a.Engine.MainWorld().Time, func() { err = tick() })
		if d.session.Stopped() == nil {
			return err
		}
		if !d.yield() {
			return errors.New("scenario stopped")
		}
	}
}
