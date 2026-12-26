//go:build aego_editor && aego_gltest && linux && cgo && !aego_nonative

package docsview

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"runtime"
	"slices"
	"testing"

	"go.akarpov.ru/aego/app/playground"
	"go.akarpov.ru/aego/engine/docs/democheck"
)

// Check the real AnimationPlayer after the contract's full warmup, not merely the runner's short bootstrap.
func TestComponentContractObservationWarmupNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	p, err := playground.New()
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := p.Docs().Get("animation.AnimationPlayer")
	if !ok || entry.Demo == nil {
		t.Fatal("AnimationPlayer demo missing")
	}
	contract := *entry.Demo
	idx := slices.IndexFunc(contract.Actions, func(a democheck.Action) bool {
		return a.Field == "animation.AnimationPlayer.Speed" && a.ID == "speed-up"
	})
	if idx < 0 || warmupFrames(contract) != 6 {
		t.Fatal("the six-frame AnimationPlayer speed contract is missing")
	}
	speed := contract.Actions[idx]
	if !slices.ContainsFunc(speed.Expected, func(expectation democheck.Expectation) bool {
		return expectation.Observable == "animation.AnimationPlayer.Time"
	}) {
		t.Fatal("the published AnimationPlayer contract does not inspect its runtime time")
	}
	ctx := context.Background()
	instance, err := (&nativeTryRunner{p: p}).Open(ctx, contract, "native")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := instance.Close(); err != nil {
			t.Error(err)
		}
	}()
	app := instance.(*nativeTryInstance).app
	if got := app.session.State().Frames; got != 4 {
		t.Fatalf("bootstrap frames = %d, want 4", got)
	}
	assertFrames := func(phase string) {
		t.Helper()
		if got, want := app.session.State().Frames, uint64(warmupFrames(contract)); got != want {
			t.Fatalf("%s observed %d frames, want %d", phase, got, want)
		}
	}
	if err := instance.Reset(ctx, contract.Reset); err != nil {
		t.Fatal(err)
	}
	before, err := instance.Observe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	assertFrames("before")
	var animationTime float64
	if err := json.Unmarshal(before.Observables["animation.AnimationPlayer.Time"], &animationTime); err != nil {
		t.Fatal(err)
	}
	if math.Abs(animationTime-0.1) > 1e-6 {
		t.Fatalf("normal-speed clip time = %f, want 0.1", animationTime)
	}
	if err := instance.Action(ctx, speed); err != nil {
		t.Fatal(err)
	}
	after, err := instance.Observe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	assertFrames("action")
	if err := json.Unmarshal(after.Observables["animation.AnimationPlayer.Time"], &animationTime); err != nil {
		t.Fatal(err)
	}
	// Six fixed steps at 4× advance the clip to 0.4 s. The four bootstrap steps alone reach only 0.267 s.
	if math.Abs(animationTime-0.4) > 1e-5 {
		t.Fatalf("warmed clip time = %f, want 0.4", animationTime)
	}
	if err := instance.Reset(ctx, contract.Reset); err != nil {
		t.Fatal(err)
	}
	reset, err := instance.Observe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	assertFrames("reset")
	if err := json.Unmarshal(reset.Observables["animation.AnimationPlayer.Time"], &animationTime); err != nil || math.Abs(animationTime-0.1) > 1e-6 {
		t.Fatalf("reset did not restore normal playback: %f, %v", animationTime, err)
	}
	if len(before.Frames) != 1 || len(after.Frames) != 1 || len(reset.Frames) != 1 || bytes.Equal(before.Frames[0].Pixels, after.Frames[0].Pixels) || !bytes.Equal(before.Frames[0].Pixels, reset.Frames[0].Pixels) {
		t.Fatal("actual warmed animation frames did not change and reset")
	}
}
