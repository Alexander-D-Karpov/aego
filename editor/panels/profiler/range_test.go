package profiler

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/core/trace"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/state"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/render/text"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/theme"
)

type callNavigation []context.Location

func (n *callNavigation) Open(l context.Location) { *n = append(*n, l) }

func recordFrames(gen uint64, cost time.Duration) *trace.Calls {
	var now time.Duration
	c := trace.NewCalls(64, func() time.Duration { return now })
	for _, f := range []uint64{10, 11, 12} {
		c.Context = trace.CallContext{Frame: f, Tick: f * 2, Generation: gen, Phase: "fixed"}
		for _, owner := range []uint64{7, 70} {
			c.Begin(trace.Call{Owner: owner, Name: "PrivateUpdate", File: "private.aes", Line: 6, Column: 2, SourceHash: [32]byte{1}}, 32)
			now += time.Microsecond
			c.Begin(trace.Call{Owner: owner, Name: "PrivateMove", File: "private.aes", Line: 9, Column: 5, Host: true, SourceHash: [32]byte{1}}, 25)
			now += cost
			c.End(20, false)
			now += time.Microsecond
			c.End(13, false)
		}
	}
	return c
}

func TestCallComparison(t *testing.T) {
	old := i18n.Default().Language()
	t.Cleanup(func() { i18n.Default().SetLanguage(old) })
	for _, lang := range []string{i18n.English, i18n.Russian} {
		i18n.Default().SetLanguage(lang)
		for _, mode := range []string{"driver", "input"} {
			t.Run(lang+"/"+mode, func(t *testing.T) {
				for _, th := range []theme.Theme{theme.Editor(), theme.Light()} {
					root := t.TempDir()
					var nav callNavigation
					warnings := new(notices)
					source := [32]byte{1}
					p := New(Deps{Root: root, Notices: warnings, Nav: &nav, SourceMatches: func(file string, hash [32]byte) bool { return file == "private.aes" && source == hash }})
					ui := core.New(text.NewFont(14, 1, 18, 14))
					ui.Theme = th
					in := new(input.State)
					v := &p.calls
					gen := uint64(8)
					v.load(recordFrames(gen, 9*time.Microsecond), true)
					v.filter, v.back, v.span = "#7", 1, 1
					frame := func(rows bool) {
						ui.Begin(in, mathx.Vec2{X: 340, Y: 600}, 1)
						ui.Region(mathx.Rect{W: 340, H: 600})
						if rows {
							p.drawCallRows(ui, v, gen)
						} else {
							p.rangeControls(ui, v, 0)
						}
						ui.End()
						in.BeginFrame()
					}
					click := func(rows bool, x, y float32) {
						pos := mathx.Vec2{X: x, Y: y}
						in.ApplyMouseMove(pos, mathx.Vec2{})
						frame(rows)
						in.ApplyMouseDown(pos, input.MouseLeft)
						frame(rows)
						in.ApplyMouseUp(pos, input.MouseLeft)
						frame(rows)
						frame(rows)
					}
					a := v.list().summary
					if len(a.rows) != 2 || a.self != 11*time.Microsecond || a.host != 9*time.Microsecond || a.first != 11 || a.last != 11 || a.generation != 8 || a.rows[0].Owner != 7 || a.rows[1].Owner != 7 {
						t.Fatal(a)
					}
					if mode == "input" {
						click(false, 65, ui.Theme.RowHeight*1.5+ui.Theme.Spacing)
						click(true, ui.Theme.RowHeight/2, ui.Theme.RowHeight*1.5)
					} else {
						p.baseline = &a
						v.caller = a.rows[1].ID
					}
					if p.baseline == nil || p.baseline.self != a.self {
						t.Fatal("pin range")
					}
					if chain := v.list().display; len(chain) != 2 || chain[0].Parent != chain[1].ID || !chain[0].Host || chain[1].Truncated {
						t.Fatal("wrong parent chain", chain)
					}
					open := func() {
						if mode == "input" {
							click(true, 90, ui.Theme.RowHeight/2)
						} else {
							p.openCall(v.list().display[0].Call, gen)
						}
					}
					open()
					source[0] = 2
					open()
					source[0] = 1
					gen++
					open()
					if len(nav) != 1 || nav[0].Path != "private.aes" || nav[0].Line != 9 || nav[0].Col != 5 || warnings.n != 2 {
						t.Fatal(nav, warnings.n)
					}
					v.load(recordFrames(gen, 4*time.Microsecond), true)
					v.back, v.span = 1, 1
					v.mode = 1
					b := v.list().summary
					if b.generation != 9 || b.first != 11 || b.last != 11 || len(b.rows) != 2 || b.self != 6*time.Microsecond || b.host != 4*time.Microsecond || p.baseline.generation != 8 || p.baseline.host != 9*time.Microsecond {
						t.Fatal("comparison", p.baseline, b)
					}
					for range 2 {
						if mode == "input" {
							click(false, 70, ui.Theme.RowHeight/2)
						} else {
							p.exportCalls(b.rows, 0)
						}
					}
					paths, err := filepath.Glob(filepath.Join(root, state.UserDir, "traces", "*.json"))
					if err != nil || len(paths) != 2 {
						t.Fatal(paths, err)
					}
					for _, name := range paths {
						data, err := os.ReadFile(name)
						if err != nil || bytes.Contains(bytes.ToLower(data), []byte("private")) {
							t.Fatal("trace read or privacy", err)
						}
						var doc struct {
							TraceEvents []struct {
								Name string
								Dur  float64
								Args struct{ FrameID uint64 }
							}
						}
						if err := json.Unmarshal(data, &doc); err != nil {
							t.Fatal(err)
						}
						e := doc.TraceEvents
						if len(e) != 4 || e[1].Args.FrameID != 11 || !strings.HasPrefix(e[2].Name, "script ") || e[2].Dur != 6 || !strings.HasPrefix(e[3].Name, "host ") || e[3].Dur != 4 {
							t.Fatal(string(data))
						}
					}
				}
			})
		}
	}
}

func TestCallTimelineSplitAndIdleCost(t *testing.T) {
	c := trace.NewCalls(8192, nil)
	for i := range 8192 {
		c.Context.Frame = uint64(i % 4096)
		c.Context.Generation = uint64(i / 1000)
		c.Begin(trace.Call{Owner: 7}, 3)
		c.End(2, false)
	}
	var v callView
	v.load(c, true)
	if len(v.segments) != 10 || v.segment != 9 {
		t.Fatal(len(v.segments), v.segment)
	}
	v.selectSegment(4, true)
	if len(v.list().display) != 96 {
		t.Fatal("overlap")
	}
	v.selectSegment(5, true)
	if len(v.list().display) != 904 {
		t.Fatal("seek")
	}
	if n := testing.AllocsPerRun(100, func() { _ = v.list() }); n != 0 {
		t.Fatal(n)
	}
	v.filter = "#70"
	if len(v.list().display) != 0 {
		t.Fatal("cached stale filter")
	}
}
