package context

import (
	"strings"

	"go.akarpov.ru/aego/core/trace"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/project/scenario"
)

func IsTestFixture(path string) bool {
	if IsScenario(path) {
		return true
	}
	name, ok := strings.CutPrefix(path, "tests/ui/")
	return ok && len(name) > len(".ui.json") && !strings.ContainsAny(name, "/\\") && strings.HasSuffix(name, ".ui.json")
}

func IsScenario(path string) bool {
	name, ok := strings.CutPrefix(path, "tests/scenarios/")
	return ok && !strings.ContainsAny(name, "/\\") && strings.HasSuffix(name, ".scenario.json")
}

type PlayCoverage struct {
	Frame, Start int
	Tick         uint64
	Hash         [32]byte
	Owners       []engine.SnapshotOwner
	Previous     bool
	HasTrace     bool
	CanRecord    bool
}

type PlayComparison struct {
	Frame, BaseFrames, Frames, First, ReplayStart int
	Reason                                        string
	Position                                      PlayPosition
	FinalMatch                                    bool
	CheckedTicks                                  int
	TickDifference                                *PlayTickDifference
	Sections                                      []PlaySection
}

type PlayTickDifference struct {
	Frame    int
	Tick     uint64
	Visit    int
	Sections []PlaySection
}

type PlaySection struct {
	Kind, ID                                 string
	Before, After                            [32]byte
	WasPresent, Present, WasCovered, Covered bool
}

type PlayPosition struct {
	Revision, Seed, Tick uint64
	Visit, Frame         int
	Scene                string
}

type PlayTape struct {
	Name, Saved string
	Bytes       int64
}

type PlayTest struct {
	Seed, Revision      uint64
	First, Last         int
	ID, Field, Expected string
}

type PlayRange struct {
	Seed, Revision uint64
	Ticks          int
	Scene          string
}

type RecordingRange struct {
	BeforeFailure int
	After         string
	Frames        int
	First, Last   int
	Audio         bool
}
type TestMovie struct {
	Width, Height, FPS, Frames, Samples, Rate, Dropped int
	Codec                                              string
}

type TestRequest struct {
	Recording  scenario.RecordingRef
	Movie      RecordingRange
	Render     bool
	Profile    bool
	Debug      bool
	File, Case string
	Seed       uint64
	Variant    string
}

type TestStep struct {
	Target, Value                 string
	TargetTick, TargetFrame       int
	LastEvent                     string
	Step, Line, Frame             int
	Tick                          uint64
	Kind, Phase, Expected, Actual string
	Failed                        bool
}
type TestFrame struct {
	File, Function string
	Line, Column   int
}
type TestReport struct {
	Preview string
	Bytes   int
	Save    func() (string, error)
}

type TestCase struct {
	Report        *TestReport
	Movie         *TestMovie
	Artifacts     []string
	Stack         []TestFrame
	Steps         []TestStep
	Seed          string
	Name, File    string
	Line          int
	Failure, Code string
	Target        string
	TargetLine    int
}

type TestRun struct {
	Calls                     *trace.Calls
	Request                   TestRequest
	Running, Stale, Cancelled bool
	Cases                     []TestCase
	Diagnostics               []ScriptProblem
	Output, Error             string
}
