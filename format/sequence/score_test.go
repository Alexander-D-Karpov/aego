package sequence

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"

	"go.akarpov.ru/aego/core/curve"
	media "go.akarpov.ru/aego/core/mediatime"
	a "go.akarpov.ru/aego/format/aetext"
)

func TestTrackCompositionAndImport(t *testing.T) {
	p := airlock(t)
	data := p.Binary()
	deps := p.Dependencies()
	want := map[string]bool{"15a10000000000000000000000000005": true, "1529ebb1b87f47ef9a223f479723fc71": true, "15d10000000000000000000000000005": true, "15f20000000000000000000000000002": true}
	for _, id := range deps {
		if !want[id.String()] {
			t.Fatal("unexpected or duplicate dependency", id)
		}
		delete(want, id.String())
	}
	if len(want) != 0 {
		t.Fatal("missing timeline dependencies", want)
	}
	data[9]++
	if _, err := Decode(data, "stale"); err == nil {
		t.Fatal("damaged artifact accepted")
	}
	db := fresh()
	r := begin(t, p, db, 1, 1, "open")
	first := r.Snapshot()
	var dst []Sample
	for _, tc := range []struct {
		at    media.Tick
		cut   string
		angle float32
	}{
		{p.Duration(), "", -1}, {p.Duration() - 1, "Platform", -1}, {11 * sec / 2, "Platform", -1}, {11*sec/2 - 1, "Archive", -1}, {5 * sec / 2, "Archive", -1}, {2 * sec, "Station", -1}, {sec * 5 / 4, "Station", 45}, {sec / 2, "Station", 0}, {sec/2 - 1, "Station", -1}, {-1, "", -1},
	} {
		dst = p.Evaluate(dst, tc.at)
		var camera string
		var movie, caption, voice, music bool
		pose := float32(-1)
		for _, v := range dst {
			switch v.Kind {
			case "shot":
				camera = v.Clip
			case "video":
				movie = v.MuteVideo && v.Clip == "Blackout" && v.Property == "Feed" && v.Source == tc.at-5*sec/2 && v.Asset.String() == "1529ebb1b87f47ef9a223f479723fc71"
			case "voice":
				voice = v.Mix.Bus == "radio" && v.Source == tc.at-5*sec/2
			case "music":
				music = v.Mix.Pan == -.25 && v.Source == tc.at-sec
			case "subtitle":
				caption = v.Key == "radio.storm"
			case "pose":
				pose = v.Value
			}
		}
		if tc.cut != camera || tc.angle != pose || movie != (tc.cut == "Archive") || caption != movie || voice != movie || music != (tc.at >= sec && tc.at < 5*sec) {
			t.Fatal(tc, dst)
		}
	}
	if r.Snapshot() != first || len(db.applied) != 0 {
		t.Fatal("scrub changed gameplay")
	}
	input, err := os.ReadFile("../../examples/last-signal/assets/airlock.aesequence")
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range [][2]string{
		{"version=1", "version=2"}, {"fps=60", "fps=0"}, {"fps=60", "fps=1 other=3"}, {"fps=60", "fps=60 fps=30"},
		{"kind=\"add\"", "kind=\"callback\""}, {"target=\"coins\"", "target=\"not-a-fact\""}, {"value=90", "value=90 ease=\"unregistered\""},
		{"start=176400000", "start=176399999"}, {"order=2", "order=1"}, {"scope=\"attempt\"", "scope=\"session\""}, {"role=\"Bridge\"", "role=\"HUD\""},
		{"pan=-0.25", "pan=1.1"}, {"pan=-0.25", "pan=-0.25 spatial=true"}, {"pan=-0.25", "muteVideo=true"}, {"bus=\"radio\"", "bus=\"a b\""},
		{"id=\"Lever\"", "id=\"Cut\""}, {"id=\"issue\"", "id=\"question\""}, {"value=5 group", "value=0.5 group"},
		{"duration=564480000", "duration=564479999"}, {"id=\"alarm\"", "id=\"alarm\" dummy=1"},
	} {
		test := strings.Replace(string(input), change[0], change[1], 1)
		if _, err := Parse([]byte(test), "test"); err == nil || test == string(input) {
			t.Fatal(change)
		}
	}
}
func TestTrackPrioritiesAndImmutability(t *testing.T) {
	base := Track{ID: "low", Kind: "property", Role: "hero", Property: "position", Clips: []Clip{{ID: "walk", Window: Window{Speed: media.Rate{Num: 1, Den: 1}, End: sec}, Keys: []Key{{At: 0, Ease: curve.Linear}, {At: sec, Value: 10}}}}}
	high := Track{ID: "high", Kind: "pose", Role: "hero", Property: "position", Clips: []Clip{{ID: "jump", Window: Window{Speed: media.Rate{Num: 1, Den: 1}, Start: sec / 2, End: sec}, FadeIn: sec / 4, FadeOut: sec / 4, Keys: []Key{{At: 0, Value: 15}}}}}
	s := Score{Rate: media.Rate{Num: 30000, Den: 1001}, Duration: sec, Iterations: 1, Roles: []Role{{ID: "hero", Kind: "actor"}}, Tracks: []Track{high, base}}
	if _, err := Compile(s); err == nil {
		t.Fatal("equal priority conflict")
	}
	s.Tracks[0].Priority = 1
	p, err := Compile(s)
	if err != nil {
		t.Fatal(err)
	}
	s.Tracks[0].Clips[0].Keys[0].Value = 0
	s.Roles[0].ID = ""
	for _, tc := range []struct {
		at            media.Tick
		value, weight float32
	}{{sec / 4, 2.5, 1}, {sec / 2, 15, 0}, {5 * sec / 8, 15, 0.5}, {7 * sec / 8, 15, 0.5}} {
		frame := p.Evaluate(nil, tc.at)
		if len(frame) != 1 || frame[0].Value != tc.value || frame[0].Weight != tc.weight {
			t.Fatal(tc, frame)
		}
	}
	dst := make([]Sample, 0, 2)
	if count := testing.AllocsPerRun(100, func() { dst = p.Evaluate(dst, sec/2) }); count != 0 {
		t.Fatal(count)
	}
}

func TestBoundsOrderingAndIteration(t *testing.T) {
	s := Score{Rate: media.Rate{Num: 60, Den: 1}, Duration: sec, Iterations: 3}
	for i := range 600 {
		s.Markers = append(s.Markers, Marker{ID: fmt.Sprint("m", i), Kind: "signal", Target: "heat", At: media.Tick(i) * sec / 600})
	}
	s.Markers = append(s.Markers, Marker{ID: "last", Kind: "signal", Target: "end", At: sec})
	for i, scope := range []string{"iteration", "run", "attempt", "world"} {
		s.Markers = append(s.Markers, Marker{ID: scope, Target: "coins", Kind: "add", Scope: scope, Group: "g" + scope, Value: a.Int(1), At: sec, Order: i + 1})
	}
	slices.Reverse(s.Markers)
	p, err := Compile(s)
	if err != nil {
		t.Fatal(err)
	}
	db := fresh()
	for i := 0; i < 2; i++ {
		r, err := p.New(Identity{"main", "case", "A", fmt.Sprint(i)}, 1, db)
		if err != nil {
			t.Fatal(err)
		}
		var signals []Signal
		step := media.Tick(math.MaxInt64)
		for round := 0; round < 10; round++ {
			var out Result
			if i == 0 {
				out, err = r.Advance(step)
			} else {
				out, err = r.Skip()
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(out.Signals) > 512 {
				t.Fatal("unbounded dispatch")
			}
			signals = append(signals, out.Signals...)
			if !out.More {
				if !out.Finished {
					t.Fatal("missing finalization")
				}
				break
			}
			step = out.Remaining
		}
		if i == 0 {
			if len(signals) != 1803 || signals[0].ID != "m0" || signals[600].ID != "last" || signals[601].ID != "m0" || signals[601].Iteration != 1 || signals[1802].ID != "last" {
				t.Fatal(len(signals))
			}
		} else if len(signals) != 0 {
			t.Fatal("signal on skip")
		}
		if db.values["coins"].Int != 13+4*int64(i) {
			t.Fatal(db.values["coins"])
		}
	}
}

func TestRestoreRejectsIncompatibleCursor(t *testing.T) {
	p := airlock(t)
	db := fresh()
	r := begin(t, p, db, 1, 1, "open")
	if _, err := r.Advance(6 * sec); err != nil {
		t.Fatal(err)
	}
	saved := r.Snapshot()
	for _, change := range []func(*State){
		func(s *State) { s.Next-- }, func(s *State) { s.Version++ }, func(s *State) { s.Revision[0]++ }, func(s *State) { s.Branch = "other" },
		func(s *State) { s.Cursor-- }, func(s *State) { s.Phase = Waiting }, func(s *State) { s.Iteration++ }, func(s *State) { s.Tries++ }, func(s *State) { s.Next = math.MaxInt },
	} {
		altered := saved
		change(&altered)
		if _, err := p.Restore(altered, 2, db); err != ErrState {
			t.Fatal(altered, err)
		}
	}
	if _, err := r.Advance(-1); err == nil || r.Snapshot() != saved {
		t.Fatal("reverse simulation")
	}
}

func BenchmarkSparseSequence(b *testing.B) {
	const count = 10_000
	const duration = 30 * 60 * sec
	t := Track{ID: "cut", Kind: "shot", Role: "cam", Property: "active"}
	for i := range media.Tick(count) {
		t.Clips = append(t.Clips, Clip{ID: fmt.Sprint("c", i), Window: Window{Start: i * duration / count, End: (i + 1) * duration / count, Speed: media.Rate{Num: 1, Den: 1}}})
	}
	p, err := Compile(Score{Duration: duration, Rate: media.Rate{Num: 24000, Den: 1001}, Iterations: 1, Roles: []Role{{ID: "cam", Kind: "shot"}}, Tracks: []Track{t}})
	if err != nil {
		b.Fatal(err)
	}
	dst := make([]Sample, 0, 1)
	at := media.Tick(0)
	b.ReportAllocs()
	for b.Loop() {
		dst = p.Evaluate(dst, at)
		at = (at + 199*sec) % duration
	}
}
