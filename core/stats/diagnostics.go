package stats

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"
)

func Version(s string) string {
	s, _, _ = strings.Cut(s, "-")
	if len(s) > 16 || strings.Count(s, ".") != 2 {
		return "unknown"
	}
	for _, part := range strings.Split(s, ".") {
		v, err := strconv.ParseUint(part, 10, 16)
		if err != nil || strconv.FormatUint(v, 10) != part {
			return "unknown"
		}
	}
	return s
}

// Metric is a closed vocabulary. No event accepts names, paths or user values.
type Metric uint8

const (
	Launch Metric = iota
	Panic
	WorkerPanic
	ScriptFault
	ScriptBudget
	FrameSpike
	Load
	FrameWork
	Import
	ImportFailed
	ImportRetry
	CacheHit
	Build
	BuildFailed
	PackageLoad
	PackageFailed
	metricCount
)

var names = [metricCount]string{"launch", "panic", "worker_panic", "script_fault", "script_budget", "frame_spike", "load", "frame_work", "import", "import_failed", "import_retry", "cache_hit", "build", "build_failed", "package_load", "package_failed"}

type Measurement struct {
	Code  string `json:"code"`
	Unit  string `json:"unit"`
	Count uint64 `json:"count"`
	Sum   uint64 `json:"sum"`
	Max   uint64 `json:"max"`
}

type Summary struct {
	Schema     int           `json:"schema"`
	Engine     string        `json:"engine"`
	Game       string        `json:"game"`
	IntervalMS int64         `json:"intervalMs"`
	Rows       []Measurement `json:"metrics"`
}

type window struct {
	since time.Time
	data  [metricCount]Measurement
}

func (w *window) record(m Metric, v uint64) {
	row := &w.data[m]
	if row.Count >= 1<<31 {
		return
	}
	row.Count++
	row.Sum += v
	row.Max = max(row.Max, v)
}

func (w *window) summary(now time.Time, engine, game string) Summary {
	out := Summary{Schema: 1, Engine: engine, Game: game, IntervalMS: now.Sub(w.since).Milliseconds()}
	for m, row := range w.data {
		if row.Count == 0 {
			continue
		}
		row.Code = names[m]
		row.Unit = "count"
		if Metric(m).duration() {
			row.Unit = "us"
		}
		out.Rows = append(out.Rows, row)
	}
	return out
}

func (m Metric) duration() bool {
	switch m {
	case Load, FrameWork, Import, Build, PackageLoad:
		return true
	}
	return false
}

// Receiver is installed by the host for this project. It must honor cancellation.
type Receiver func(context.Context, Summary) error

type Diagnostics struct {
	mu             sync.Mutex
	engine, game   string
	enabled        bool
	local, pending window
	receiver       Receiver
	cancel         context.CancelFunc
	inFlight       bool
	generation     uint64
	failed         uint64
}

func NewDiagnostics(engine, game string, receive Receiver) *Diagnostics {
	return &Diagnostics{engine: Version(engine), game: Version(game), enabled: true, receiver: receive, local: window{since: time.Now()}}
}

func (d *Diagnostics) Count(m Metric) {
	if d != nil && m < metricCount && !m.duration() {
		d.record(m, 1)
	}
}

func (d *Diagnostics) Duration(m Metric, t time.Duration) {
	if d != nil && m.duration() && t >= 0 {
		d.record(m, uint64(min(t, time.Hour).Microseconds()))
	}
}

func (d *Diagnostics) record(m Metric, v uint64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.enabled {
		return
	}
	d.local.record(m, v)
	if d.cancel != nil {
		d.pending.record(m, v)
	}
}

type Status struct {
	Enabled, Configured, Sharing, Busy bool
	Failed                             uint64
}

func (d *Diagnostics) Snapshot() (Summary, Status) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.local.summary(time.Now(), d.engine, d.game), Status{d.enabled, d.receiver != nil, d.cancel != nil, d.inFlight, d.failed}
}

func (d *Diagnostics) Enable(on bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.enabled = on
	if !on {
		d.revoke()
	}
}

func (d *Diagnostics) Clear() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.revoke()
	d.local = window{since: time.Now()}
	d.failed = 0
}

func (d *Diagnostics) revoke() {
	if d.cancel != nil {
		d.cancel()
		d.cancel = nil
	}
	d.generation++
	d.pending = window{}
}

// Share never backfills local events recorded before consent.
func (d *Diagnostics) Share(consent bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.revoke()
	if !consent {
		return nil
	}
	if !d.enabled || d.receiver == nil {
		return errors.New("metrics disabled or receiver unavailable")
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.cancel = cancel
	d.pending = window{since: time.Now()}
	go d.pump(ctx, d.generation)
	return nil
}

func (d *Diagnostics) pump(ctx context.Context, generation uint64) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			d.flush(ctx, generation)
		}
	}
}

// At most one in-flight summary and one fixed-size pending window per project.
func (d *Diagnostics) flush(ctx context.Context, generation uint64) {
	d.mu.Lock()
	if generation != d.generation || d.cancel == nil || d.inFlight {
		d.mu.Unlock()
		return
	}
	now := time.Now()
	batch := d.pending.summary(now, d.engine, d.game)
	if len(batch.Rows) == 0 {
		d.mu.Unlock()
		return
	}
	d.pending = window{since: now}
	d.inFlight = true
	d.mu.Unlock()
	req, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	failed := true
	defer func() {
		recover()
		d.mu.Lock()
		d.inFlight = false
		if failed && d.generation == generation {
			d.failed++
		}
		d.mu.Unlock()
	}()
	if req.Err() == nil {
		failed = d.receiver(req, batch) != nil
	}
}
