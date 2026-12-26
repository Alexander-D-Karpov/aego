package democheck

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

type joinedRunner struct {
	fakeRunner
	arrived *atomic.Int32
	ready   chan struct{}
}

func (r *joinedRunner) Open(ctx context.Context, c Contract, env string) (Instance, error) {
	if r.arrived.Add(1) == 3 {
		close(r.ready)
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-r.ready:
		return r.fakeRunner.Open(ctx, c, env)
	}
}

type testPool struct {
	*joinedRunner
	workers []Runner
}

func (p testPool) BrowserWorkers(env string) []Runner {
	if env == "chromium" {
		return p.workers
	}
	return nil
}

func TestParallelProbesJoinBeforeReporting(t *testing.T) {
	_, contract := fixture()
	var arrived atomic.Int32
	ready := make(chan struct{})
	worker := func() *joinedRunner { return &joinedRunner{arrived: &arrived, ready: ready} }
	native, a, b := worker(), worker(), worker()
	b.fault = "no-op"
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	jobs := []probe{{contract: contract, env: "chromium"}, {contract: contract, env: "native"}, {contract: contract, env: "chromium"}}
	runProbes(ctx, jobs, testPool{native, []Runner{a, b}})
	if ctx.Err() != nil || native.closed != 1 || a.closed != 1 || b.closed != 1 {
		t.Fatalf("incomplete sessions: %v, closed %d/%d/%d", ctx.Err(), native.closed, a.closed, b.closed)
	}
	if jobs[1].err != nil || (jobs[0].err == nil) == (jobs[2].err == nil) {
		t.Fatalf("want one browser failure and native success, got %v/%v/%v", jobs[0].err, jobs[1].err, jobs[2].err)
	}
}
