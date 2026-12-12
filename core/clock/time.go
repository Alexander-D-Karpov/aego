package clock

import "math"

type Domain uint8

const (
	Real Domain = iota
	Game
	Fixed
	Editor
	Audio
	DomainCount
)

const (
	MaxScale    = 8
	MaxHitstops = 8
)

type Span struct {
	Delta   float64
	Elapsed float64
	Scale   float64
	Paused  bool
}

type Config struct {
	FixedDelta    float64
	MaxFrameDelta float64
	MaxFixedSteps int
}

func (c Config) WithDefaults() Config {
	if c.FixedDelta <= 0 {
		c.FixedDelta = DefaultFixedDelta
	}
	if c.MaxFrameDelta <= 0 {
		c.MaxFrameDelta = DefaultMaxFrameDelta
	}
	if c.MaxFixedSteps <= 0 {
		c.MaxFixedSteps = DefaultMaxSteps
	}
	return c
}

type Plan struct {
	Steps   int
	Update  bool
	Paused  bool
	Barrier bool
}

type HitstopToken uint64

type hitstopSlot struct {
	token    HitstopToken
	owner    string
	scale    float64
	deadline float64
	active   bool
}

// SimProfile exposes bounded fast-forward and simulation accounting diagnostics.
type SimProfile struct {
	RequestedScale    float64
	EffectiveScale    float64
	PlannedSteps      int
	ExecutedSteps     int
	MaxFixedSteps     int
	DroppedSteps      uint64
	ClampedTime       float64
	StepBudgetLimited bool
	HitstopActive     bool
	BarrierActive     bool
}

type step uint8

const (
	stepNone step = iota
	stepFixed
	stepFrame
)

type Time struct {
	cfg           Config
	spans         [DomainCount]Span
	scale         float64
	paused        bool
	barrier       bool
	pending       step
	acc           float64
	alpha         float64
	mono          float64
	frame         uint64
	updates       uint64
	tick          uint64
	dropped       uint64
	clamped       float64
	lastGame      float64
	lastReal      float64
	plannedSteps  int
	executedSteps int
	stepStepped   bool
	budgetLimited bool
	hitSeq        HitstopToken
	hitstops      [MaxHitstops]hitstopSlot
}

func NewTime(cfg Config) *Time {
	t := &Time{scale: 1}
	t.Configure(cfg)
	return t
}

func (t *Time) Configure(cfg Config) {
	t.cfg = cfg.WithDefaults()
}

func (t *Time) Config() Config {
	return t.cfg
}

func (t *Time) FixedDelta() float64 {
	return t.cfg.FixedDelta
}

func (t *Time) Span(d Domain) Span {
	if d >= DomainCount {
		return Span{}
	}
	return t.spans[d]
}

func (t *Time) Frame() uint64 {
	return t.frame
}

func (t *Time) Updates() uint64 {
	return t.updates
}

func (t *Time) Tick() uint64 {
	return t.tick
}

func (t *Time) Alpha() float64 {
	return t.alpha
}

// BaseScale returns the user/gameplay requested time scale before hitstop overrides.
func (t *Time) BaseScale() float64 {
	return t.scale
}

// Scale returns the currently active time scale (including any active hitstop).
func (t *Time) Scale() float64 {
	return t.activeScale()
}

func (t *Time) Paused() bool {
	return t.paused
}

func (t *Time) IsPaused() bool {
	return t.paused
}

func (t *Time) Barrier() bool {
	return t.barrier
}

// SetBarrier controls the streaming/async simulation barrier without changing user pause or accumulating fixed-step debt.
func (t *Time) SetBarrier(on bool) {
	t.barrier = on
}

// UnclampedDelta is the last real frame interval before applying this world's budget.
// Hosts pass it to nested worlds so each clock applies its own clamp and deadlines.
func (t *Time) UnclampedDelta() float64 { return t.lastReal }

func (t *Time) Monotonic() float64 {
	return t.mono
}

func (t *Time) DroppedSteps() uint64 {
	return t.dropped
}

func (t *Time) ClampedTime() float64 {
	return t.clamped
}

func (t *Time) PlannedSteps() int {
	return t.plannedSteps
}

func (t *Time) ExecutedSteps() int {
	return t.executedSteps
}

func (t *Time) Profile() SimProfile {
	req := t.activeScale()
	eff := 0.0
	if t.lastReal > 0 {
		eff = (float64(t.executedSteps) * t.cfg.FixedDelta) / t.lastReal
	}
	return SimProfile{
		RequestedScale:    req,
		EffectiveScale:    eff,
		PlannedSteps:      t.plannedSteps,
		ExecutedSteps:     t.executedSteps,
		MaxFixedSteps:     t.cfg.MaxFixedSteps,
		DroppedSteps:      t.dropped,
		ClampedTime:       t.clamped,
		StepBudgetLimited: t.budgetLimited,
		HitstopActive:     t.HitstopActive(),
		BarrierActive:     t.barrier,
	}
}

func (t *Time) SetScale(s float64) {
	if math.IsNaN(s) || s < 0 {
		s = 0
	}
	t.scale = min(s, MaxScale)
}

func (t *Time) SetPaused(on bool) {
	t.paused = on
	t.pending = stepNone
}

func (t *Time) StepFixed() {
	if t.paused {
		t.pending = stepFixed
	}
}

func (t *Time) StepFrame() {
	if t.paused {
		t.pending = stepFrame
	}
}

// RequestHitstop applies a timed scale override. Overlapping requests use the lowest scale.
// It returns zero if the duration is invalid or all slots have active owners.
func (t *Time) RequestHitstop(owner string, scale, duration float64) HitstopToken {
	if duration <= 0 || math.IsNaN(duration) || math.IsInf(duration, 0) {
		return 0
	}
	if math.IsNaN(scale) || scale < 0 {
		scale = 0
	}
	scale = min(scale, MaxScale)
	for i := range t.hitstops {
		if !t.hitstops[i].active {
			t.hitSeq++
			t.hitstops[i] = hitstopSlot{
				token: t.hitSeq, owner: owner, scale: scale,
				deadline: t.mono + duration, active: true,
			}
			return t.hitSeq
		}
	}
	return 0
}

// ReleaseHitstop cancels an active hitstop by token. Returns true if it was active.
func (t *Time) ReleaseHitstop(tok HitstopToken) bool {
	if tok == 0 {
		return false
	}
	for i := range t.hitstops {
		if t.hitstops[i].active && t.hitstops[i].token == tok {
			t.hitstops[i] = hitstopSlot{}
			return true
		}
	}
	return false
}

// ClearHitstops removes all active hitstop requests.
func (t *Time) ClearHitstops() {
	t.hitstops = [MaxHitstops]hitstopSlot{}
}

func (t *Time) HitstopActive() bool {
	for i := range t.hitstops {
		if t.hitstops[i].active {
			return true
		}
	}
	return false
}

func (t *Time) expireHitstops() {
	for i := range t.hitstops {
		if t.hitstops[i].active && t.mono+stepEpsilon >= t.hitstops[i].deadline {
			t.hitstops[i] = hitstopSlot{}
		}
	}
}

func (t *Time) activeScale() float64 {
	s := t.scale
	for i := range t.hitstops {
		if t.hitstops[i].active && t.hitstops[i].scale < s {
			s = t.hitstops[i].scale
		}
	}
	return s
}

// ResetInterpolation clears residual fixed accumulator after a teleport or state restore.
func (t *Time) ResetInterpolation() {
	t.acc = 0
	t.alpha = 0
}

// BeginTick advances the authoritative tick counter and commits one fixed step of time.
func (t *Time) BeginTick() uint64 {
	t.tick++
	t.executedSteps++
	fd := t.cfg.FixedDelta
	if !t.stepStepped {
		t.acc -= fd
		if t.acc < 0 {
			t.acc = 0
		}
	}
	t.spans[Fixed].Elapsed += fd
	if !t.spans[Game].Paused && t.plannedSteps > 0 && t.spans[Game].Delta == 0 {
		t.spans[Game].Elapsed += fd
	}
	t.alpha = min(max(t.acc/fd, 0), 1-stepEpsilon)
	return t.tick
}

// FinishTicks finalizes fixed-step accounting, including after a debugger interruption.
func (t *Time) FinishTicks(executed int) {
	fd := t.cfg.FixedDelta
	if executed < t.plannedSteps && !t.stepStepped {
		// Keep the remainder in [0, fd) to bound backlog and interpolation alpha after interruption.
		if t.acc >= fd {
			t.acc = math.Mod(t.acc, fd)
		}
		if t.paused || t.barrier {
			// A breakpoint or streaming barrier can interrupt a planned frame.
			unrun := float64(t.plannedSteps-executed) * fd
			if t.spans[Game].Delta >= unrun {
				t.spans[Game].Delta -= unrun
				t.spans[Game].Elapsed = max(0, t.spans[Game].Elapsed-unrun)
			}
		}
	} else if !t.stepStepped && t.acc >= fd {
		t.acc = math.Mod(t.acc, fd)
	}
	t.alpha = t.acc / fd
	if t.alpha < 0 {
		t.alpha = 0
	} else if t.alpha >= 1 {
		t.alpha = math.Mod(t.alpha, 1)
	}
}

func (t *Time) planSteps(limit int) int {
	fd := t.cfg.FixedDelta
	steps := int((t.acc + stepEpsilon) / fd)
	t.budgetLimited = false
	if steps > limit {
		over := steps - limit
		t.dropped += uint64(over)
		steps = limit
		t.budgetLimited = true
		// Discard excess backlog immediately so accumulator holds only the steps we will run + sub-step remainder.
		rem := math.Mod(t.acc, fd)
		t.acc = float64(steps)*fd + rem
	}
	return steps
}

func (t *Time) set(d Domain, delta float64) {
	s := &t.spans[d]
	s.Delta, s.Scale, s.Paused = delta, 1, false
	s.Elapsed += delta
}

func (t *Time) Begin(real float64) Plan {
	if real < 0 || math.IsNaN(real) || math.IsInf(real, 0) {
		real = 0
	}
	rawReal := real
	if real > t.cfg.MaxFrameDelta {
		t.clamped += real - t.cfg.MaxFrameDelta
		real = t.cfg.MaxFrameDelta
	}
	t.mono += rawReal
	t.expireHitstops()
	t.lastReal = rawReal
	t.frame++
	t.plannedSteps = 0
	t.executedSteps = 0
	t.stepStepped = false
	t.budgetLimited = false

	fd := t.cfg.FixedDelta
	effScale := t.activeScale()
	var plan Plan
	var game float64

	switch {
	case t.barrier:
		plan.Paused = true
		plan.Barrier = true
	case !t.paused:
		game = real * effScale
		t.acc += game
		plan.Update = true
		plan.Steps = t.planSteps(t.cfg.MaxFixedSteps)
		if game > 0 {
			t.lastGame = game
		}
	case t.pending == stepFixed:
		plan.Steps = 1
		t.stepStepped = true
	case t.pending == stepFrame:
		game = t.lastGame
		if game <= 0 {
			game = fd
		}
		t.acc += game
		plan.Update = true
		if t.acc+stepEpsilon >= fd {
			plan.Steps = 1
		}
	}
	t.pending = stepNone
	t.plannedSteps = plan.Steps
	if plan.Update || plan.Steps > 0 {
		t.updates++
	}
	if !t.barrier {
		plan.Paused = t.paused && !plan.Update
	}

	t.set(Real, real)
	t.set(Editor, real)
	t.set(Audio, real)

	g := &t.spans[Game]
	g.Delta, g.Scale, g.Paused = game, effScale, t.paused || t.barrier
	if plan.Update {
		g.Elapsed += game
	} else if t.stepStepped {
		g.Elapsed += float64(plan.Steps) * fd
	}

	f := &t.spans[Fixed]
	f.Delta, f.Scale, f.Paused = fd, effScale, t.paused || t.barrier

	// Preview alpha assuming all planned steps execute; BeginTick and FinishTicks keep it exact.
	rem := t.acc
	if !t.stepStepped && plan.Steps > 0 {
		rem = max(0, t.acc-float64(plan.Steps)*fd)
		if rem >= fd {
			rem = math.Mod(rem, fd)
		}
	}
	t.alpha = rem / fd
	return plan
}
