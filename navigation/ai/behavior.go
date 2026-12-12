package ai

import (
	"aego/core/mathx"
	"aego/core/rewind"
	"maps"
	"slices"
)

// Behavior tree with a typed blackboard, bounded evaluation and rewind hashing.
type BTStatus uint8

const (
	BTFailure BTStatus = iota
	BTSuccess
	BTRunning
)

type Blackboard struct {
	ints   map[string]int64
	floats map[string]float32
	bools  map[string]bool
	vecs   map[string]mathx.Vec2
}

func NewBlackboard() *Blackboard {
	return &Blackboard{
		ints:   map[string]int64{},
		floats: map[string]float32{},
		bools:  map[string]bool{},
		vecs:   map[string]mathx.Vec2{},
	}
}

func (b *Blackboard) SetInt(k string, v int64)       { b.ints[k] = v }
func (b *Blackboard) Int(k string) int64             { return b.ints[k] }
func (b *Blackboard) SetFloat(k string, v float32)   { b.floats[k] = v }
func (b *Blackboard) Float(k string) float32         { return b.floats[k] }
func (b *Blackboard) SetBool(k string, v bool)       { b.bools[k] = v }
func (b *Blackboard) Bool(k string) bool             { return b.bools[k] }
func (b *Blackboard) SetVec2(k string, v mathx.Vec2) { b.vecs[k] = v }
func (b *Blackboard) Vec2(k string) mathx.Vec2       { return b.vecs[k] }

type BTContext struct {
	Board      *Blackboard
	Dt         float32
	StepsTaken int
	MaxSteps   int
}

type BTNode interface {
	Tick(ctx *BTContext) BTStatus
	Cancel(ctx *BTContext)
}

type btCursor struct {
	next   int
	active bool
}

// A yielded composite resumes at the first unfinished child. Traversal into a
// suspended composite was already charged when it began; each leaf tick costs
// one step, including ticks of a long-running action.
func (c *btCursor) tick(ctx *BTContext, children []BTNode, stop BTStatus) BTStatus {
	for c.next < len(children) {
		child := children[c.next]
		resume := false
		if c.active {
			switch child.(type) {
			case *BTSequence, *BTSelector:
				resume = true
			}
		}
		if !resume {
			if ctx.MaxSteps > 0 && ctx.StepsTaken >= ctx.MaxSteps {
				return BTRunning
			}
			ctx.StepsTaken++
		}
		status := child.Tick(ctx)
		if status == BTRunning {
			c.active = true
			return BTRunning
		}
		c.active = false
		if status == stop {
			c.next = 0
			return stop
		}
		c.next++
	}
	c.next = 0
	if stop == BTFailure {
		return BTSuccess
	}
	return BTFailure
}

func (c *btCursor) cancel(ctx *BTContext, children []BTNode) {
	if c.active && c.next < len(children) {
		children[c.next].Cancel(ctx)
	}
	*c = btCursor{}
}

type BTSequence struct {
	Children []BTNode
	cursor   btCursor
}

func (s *BTSequence) Tick(ctx *BTContext) BTStatus { return s.cursor.tick(ctx, s.Children, BTFailure) }
func (s *BTSequence) Cancel(ctx *BTContext)        { s.cursor.cancel(ctx, s.Children) }

type BTSelector struct {
	Children []BTNode
	cursor   btCursor
}

func (s *BTSelector) Tick(ctx *BTContext) BTStatus { return s.cursor.tick(ctx, s.Children, BTSuccess) }
func (s *BTSelector) Cancel(ctx *BTContext)        { s.cursor.cancel(ctx, s.Children) }

type BTCondition struct {
	Check func(*BTContext) bool
}

func (c BTCondition) Tick(ctx *BTContext) BTStatus {
	if c.Check != nil && c.Check(ctx) {
		return BTSuccess
	}
	return BTFailure
}

func (BTCondition) Cancel(*BTContext) {}

type BTAction struct {
	Name     string
	OnTick   func(*BTContext) BTStatus
	OnCancel func(*BTContext)
}

func (a BTAction) Tick(ctx *BTContext) BTStatus {
	if a.OnTick == nil {
		return BTSuccess
	}
	return a.OnTick(ctx)
}

func (a BTAction) Cancel(ctx *BTContext) {
	if a.OnCancel != nil {
		a.OnCancel(ctx)
	}
}

func (b *Blackboard) Hash(h *rewind.Hasher) {
	h.String("ai.blackboard")
	hashBoardValues(h, b.ints, h.I64)
	hashBoardValues(h, b.floats, h.F32)
	hashBoardValues(h, b.bools, h.Bool)
	hashBoardValues(h, b.vecs, func(v mathx.Vec2) { h.F32(v.X); h.F32(v.Y) })
}

func hashBoardValues[T any](h *rewind.Hasher, values map[string]T, write func(T)) {
	h.Int(len(values))
	for _, key := range slices.Sorted(maps.Keys(values)) {
		h.String(key)
		write(values[key])
	}
}
