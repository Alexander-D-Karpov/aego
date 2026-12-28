package run

import (
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strings"

	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/core/rewind"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/sdk"
)

const (
	defaultDetFrames = 600
	defaultDetEvery  = 60
	defaultDetSeed   = 1
	defaultDetStep   = 1.0 / 60
)

type DeterminismOptions struct {
	Frames    int
	Every     int
	Seed      uint64
	FrameTime float64
	ScenePath string
	Strict    bool
}

type FrameDigest struct {
	Frame  int
	Tick   uint64
	Digest string
}

type DeterminismReport struct {
	Version                    int
	Tick, OtherTick            uint64
	Fixed                      bool
	Section, Owner, OtherOwner string
	Before, After              string
	Checkpoints                []FrameDigest
	Frames                     int
	Diverged                   int
	Hash                       [32]byte
	Covered                    []string
	Skipped                    []string
	SnapshotOwners             []engine.SnapshotOwner
}

func (o DeterminismOptions) withDefaults() DeterminismOptions {
	if o.Frames <= 0 {
		o.Frames = defaultDetFrames
	}
	if o.Every <= 0 {
		o.Every = defaultDetEvery
	}
	if o.Seed == 0 {
		o.Seed = defaultDetSeed
	}
	if o.FrameTime <= 0 {
		o.FrameTime = defaultDetStep
	}
	return o
}

// LegacyWorldHash reads unversioned CLI state checks from before owner framing.
func LegacyWorldHash(w *engine.World, h *rewind.Hasher) (sum [32]byte, covered, skipped []string) {
	h.Reset()
	w.Time.Hash(h)
	if w.Random != nil {
		h.U64(w.Random.State())
	}
	w.EachOwner(func(id string, v any) {
		k, ok := rewind.Of(v)
		if !ok {
			skipped = append(skipped, id)
			return
		}
		covered = append(covered, id)
		h.String(id)
		k.Hash(h)
	})
	return h.Sum(), covered, skipped
}

func determinismPass(p *project.Project, o DeterminismOptions, mods []sdk.Module, trace *stateTrace, rep *DeterminismReport, replay bool) error {
	a, err := Open(p, Config{Headless: true, frameJobs: true, FrameTime: o.FrameTime, Seed: o.Seed, ScenePath: o.ScenePath, Logger: log.Nop(), NoProfile: true}, mods...)
	if err != nil {
		return err
	}
	defer a.Close()
	w := a.Engine.MainWorld()
	h := rewind.NewHasher()
	driver := a.Driver()
	var parts []engine.StateSection
	var frame int
	sample := func(fixed bool) {
		if err != nil || rep.Diverged != 0 {
			return
		}
		var sum [32]byte
		sum, parts = w.StateDigest(h, parts)
		rep.coverage(parts)
		if o.Strict && len(rep.Skipped) > 0 {
			err = fmt.Errorf("state hash is missing owner %q at frame %d", rep.Skipped[0], frame)
			return
		}
		pt := checkpoint{frame: frame, tick: w.Time.Tick(), fixed: fixed, sum: sum}
		if replay {
			trace.compare(pt, parts, rep)
			return
		}
		err = trace.append(pt, parts)
		if !fixed && (frame%o.Every == 0 || frame == o.Frames) {
			rep.Hash = sum
			rep.Checkpoints = append(rep.Checkpoints, FrameDigest{frame, pt.tick, hex.EncodeToString(sum[:])})
		}
	}
	prev := w.AfterFixed
	w.AfterFixed = func() {
		if prev != nil {
			prev()
		}
		sample(true)
	}
	defer func() { w.AfterFixed = prev }()
	for frame = 1; frame <= o.Frames; frame++ {
		if !a.Engine.Step(driver) {
			return fmt.Errorf("the game stopped at frame %d: %v", frame, a.Engine.Err())
		}
		sample(false)
		if frame == o.Frames || err != nil || rep.Diverged != 0 {
			rep.SnapshotOwners = w.SnapshotCoverage()
		}
		if err != nil || rep.Diverged != 0 {
			return err
		}
	}
	return nil
}

func Determinism(p *project.Project, o DeterminismOptions, mods ...sdk.Module) (DeterminismReport, error) {
	o = o.withDefaults()
	var trace stateTrace
	rep := DeterminismReport{Version: engine.StateHashVersion, Frames: o.Frames}
	if err := determinismPass(p, o, mods, &trace, &rep, false); err != nil {
		return rep, err
	}
	if err := determinismPass(p, o, mods, &trace, &rep, true); err != nil {
		return rep, err
	}
	if rep.Diverged == 0 && trace.read != len(trace.points) {
		pt := trace.points[trace.read]
		rep.Diverged, rep.Tick, rep.Fixed, rep.Section = pt.frame, pt.tick, pt.fixed, "schedule"
	}
	return rep, nil
}

func WantsDeterminism(args []string) bool {
	for _, a := range args {
		switch {
		case a == "-determinism" || a == "--determinism":
			return true
		case strings.HasPrefix(a, "-determinism=") || strings.HasPrefix(a, "--determinism="):
			return !strings.HasSuffix(a, "=false")
		}
	}
	return false
}

func determinismTool(p *project.Project, args []string, stdout, stderr io.Writer, mods []sdk.Module) int {
	fs := flag.NewFlagSet("test --determinism", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Bool("determinism", true, "run the main scene twice and compare state hashes")
	frames := fs.Int("frames", defaultDetFrames, "frames per run")
	every := fs.Int("every", defaultDetEvery, "frames between hash checkpoints")
	seed := fs.Uint64("seed", defaultDetSeed, "random seed of both runs")
	scenePath := fs.String("scene", "", "scene file instead of the main scene")
	strict := fs.Bool("strict", false, "reject owners without a state hash")
	asJSON := fs.Bool("json", false, "write the structured determinism report")
	verbose := fs.Bool("v", false, "list the services the hash covers and skips")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *frames <= 0 || *every <= 0 {
		fmt.Fprintln(stderr, "frames and every must be positive")
		return 2
	}
	rep, err := Determinism(p, DeterminismOptions{Strict: *strict, Frames: *frames, Every: *every, Seed: *seed, ScenePath: *scenePath}, mods...)
	if *asJSON {
		if encodeErr := json.NewEncoder(stdout).Encode(rep); encodeErr != nil {
			fmt.Fprintln(stderr, encodeErr)
			return 1
		}
		if err == nil && rep.Diverged == 0 {
			return 0
		}
	}
	if err != nil {
		fmt.Fprintln(stderr, "aego:", err)
		return 1
	}
	if *verbose && !*asJSON {
		fmt.Fprintln(stdout, "covered: "+strings.Join(rep.Covered, ", "))
		for _, v := range rep.SnapshotOwners {
			version := "none"
			if v.CodecVersion != 0 {
				version = fmt.Sprint(v.CodecVersion)
			}
			fmt.Fprintf(stdout, "snapshot %q: hash=%t codec=%s\n", v.ID, v.HasHash, version)
		}
		if len(rep.Skipped) > 0 {
			fmt.Fprintln(stdout, "not covered: "+strings.Join(rep.Skipped, ", "))
		}
	}
	if rep.Diverged > 0 {
		phase := "frame end"
		if rep.Fixed {
			phase = "fixed end"
		}
		fmt.Fprintf(stderr, "determinism: first difference at frame %d of %d, tick %d (%s), %s %q / %q: %s / %s\n", rep.Diverged, rep.Frames, rep.Tick, phase, rep.Section, rep.Owner, rep.OtherOwner, rep.Before, rep.After)
		return 1
	}
	fmt.Fprintf(stdout, "determinism: ok, %d frames, %s\n", rep.Frames, hex.EncodeToString(rep.Hash[:8]))
	return 0
}
