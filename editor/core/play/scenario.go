package play

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/scene/sceneio"
)

func (c *Controller) observeActions() {
	w := c.world
	src, ok := engine.ServiceOf[inputactions.HistorySource](w, inputactions.ReaderID)
	if !ok {
		return
	}
	h := c.hist
	h.actions = src.StartFixedHistory()
	h.testSource = true
	prev := w.AfterFixed
	w.AfterFixed = func() {
		if prev != nil {
			prev()
		}
		if h.testSource && h.end < 0 && !w.Replaying() {
			h.actions.ObserveTick(w.Time.Tick())
		}
	}
}

func (c *Controller) TestRange() context.PlayRange {
	h := c.hist
	if !c.Held() || c.ScriptStopped() || h == nil || !h.testSource || c.rebase || c.beyond {
		return context.PlayRange{}
	}
	if c.cursor == 0 || c.cursor > h.usable() || c.assetRev != c.ctx.AssetRev || len(h.scenes) != 1 || c.world.Time.Tick() != h.frames[c.cursor-1].tick {
		return context.PlayRange{}
	}
	return context.PlayRange{Seed: c.seed, Revision: c.playRevision, Ticks: int(min(c.world.Time.Tick(), 36000)), Scene: h.name}
}

type testPlan struct {
	Version   int        `json:"version"`
	ID        string     `json:"id"`
	Project   string     `json:"project"`
	Scene     string     `json:"scene"`
	Seed      string     `json:"seed"`
	FixedHz   int        `json:"fixedHz"`
	MaxFrames int        `json:"maxFrames"`
	Input     testInput  `json:"input"`
	Steps     []testStep `json:"steps"`
}
type testInput struct {
	File    string `json:"file"`
	Project string `json:"project"`
	SHA256  string `json:"sha256"`
}
type testStep struct {
	Tick   int              `json:"tick"`
	Phase  string           `json:"phase"`
	Mark   string           `json:"mark,omitempty"`
	Assert *scriptAssertion `json:"assert,omitempty"`
}
type scriptAssertion struct {
	Script string `json:"script"`
	Equals string `json:"equals"`
}

var testID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,95}$`)

func (c *Controller) CreateTest(r context.PlayTest) (string, error) {
	src := c.TestRange()
	if src.Seed == 0 || src.Seed != r.Seed || src.Revision != r.Revision || r.First < 1 || r.Last < r.First || r.Last > src.Ticks {
		return "", errors.New(i18n.Tr("editor.play.test_range", "Pause Play and select a valid tick range from one saved scene."))
	}
	if !testID.MatchString(r.ID) || strings.Count(r.Field, ".") < 2 || strings.TrimSpace(r.Expected) == "" || len(r.Field) > 256 || len(r.Expected) > 4096 {
		return "", errors.New(i18n.Tr("editor.play.test_expect", "Check the test name, Node.Script.field and expected value."))
	}
	h := c.hist
	d := c.ctx.Docs.Get(c.doc)
	if d == nil || d.Path != src.Scene || d.Dirty() || !bytes.Equal(h.data, sceneio.Save(d.Scene())) {
		return "", errors.New(i18n.Tr("editor.play.test_scene", "The source scene changed. Restart Play from the saved scene."))
	}
	hz := int(math.Round(1 / c.world.Time.FixedDelta()))
	if hz < 1 || hz > 240 || 1/float64(hz) != c.world.Time.FixedDelta() {
		return "", errors.New("expected an integer fixed rate from 1 to 240 Hz")
	}
	for _, f := range h.frames[:c.cursor] {
		if f.externalEnd > 0 || f.scale != 1 || f.hitstop != 0 || f.paused && f.step != stepFixed {
			return "", errors.New(i18n.Tr("editor.play.test_timing", "This range needs external results or clock changes. Choose an earlier end tick."))
		}
		if f.tick >= uint64(r.Last) {
			break
		}
	}
	p := c.ctx.Project
	tape, err := h.actions.Prefix(p.Module, r.Seed, hz, r.Last)
	if err != nil {
		return "", err
	}
	plan := testPlan{
		Version: 1, ID: r.ID, Project: p.Module, Scene: src.Scene, Seed: strconv.FormatUint(r.Seed, 10),
		FixedHz: hz, MaxFrames: r.Last,
		Input: testInput{Project: p.Module, File: r.ID, SHA256: fmt.Sprintf("%x", sha256.Sum256(tape))},
		Steps: []testStep{
			{Tick: r.First, Phase: "after", Mark: "start"},
			{Tick: r.Last, Phase: "after", Assert: &scriptAssertion{Script: r.Field, Equals: r.Expected}},
		},
	}
	data, err := json.MarshalIndent(plan, "", "  ")
	if err != nil {
		return "", err
	}
	name := "tests/scenarios/" + r.ID
	path := name + ".scenario.json"
	if c.ctx.Docs.Script(path) != nil {
		return "", fmt.Errorf("%s: %w", path, os.ErrExist)
	}
	root, err := os.OpenRoot(p.Root)
	if err != nil {
		return "", err
	}
	defer root.Close()
	if err = root.MkdirAll("tests/scenarios", 0755); err != nil {
		return "", err
	}
	if err = writeNew(root, name+".aeinput", tape); err != nil {
		return "", err
	}
	if err = writeNew(root, path, append(data, '\n')); err != nil {
		return "", errors.Join(err, root.Remove(name+".aeinput"))
	}
	return path, nil
}

func writeNew(root *os.Root, path string, b []byte) error {
	f, err := root.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err = errors.Join(err, f.Close()); err != nil {
		return errors.Join(err, root.Remove(path))
	}
	return nil
}
