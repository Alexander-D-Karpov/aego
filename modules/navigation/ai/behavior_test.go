package ai

import (
	"testing"

	"go.akarpov.ru/aego/core/rewind"
)

func TestBehaviorBudgetResumesNestedSearchAndCancelsOnlyRunningAction(t *testing.T) {
	var attempts, ticks, cancels int
	action := BTAction{
		OnTick:   func(*BTContext) BTStatus { ticks++; return BTRunning },
		OnCancel: func(*BTContext) { cancels++ },
	}
	root := &BTSequence{Children: []BTNode{&BTSelector{Children: []BTNode{
		BTCondition{Check: func(*BTContext) bool { attempts++; return false }},
		action,
	}}}}
	ctx := &BTContext{MaxSteps: 1}
	root.Cancel(ctx)
	for i := 0; i < 4; i++ {
		ctx.StepsTaken = 0
		if status := root.Tick(ctx); status != BTRunning || ctx.StepsTaken != 1 {
			t.Fatalf("tick %d returned %v after %d evaluations", i, status, ctx.StepsTaken)
		}
	}
	root.Cancel(ctx)
	root.Cancel(ctx)
	if attempts != 1 || ticks != 2 || cancels != 1 {
		t.Fatalf("condition=%d action=%d cancels=%d", attempts, ticks, cancels)
	}
}

func TestBlackboardHashIncludesKeysAndValues(t *testing.T) {
	sum := func(board *Blackboard) [32]byte {
		h := rewind.NewHasher()
		board.Hash(h)
		return h.Sum()
	}
	a, b := NewBlackboard(), NewBlackboard()
	a.SetInt("hearing", 4)
	a.SetInt("vision", 7)
	b.SetInt("vision", 7)
	b.SetInt("hearing", 4)
	if sum(a) != sum(b) {
		t.Fatal("insertion order changed the simulation digest")
	}
	b.SetInt("hearing", 9)
	if sum(a) == sum(b) {
		t.Fatal("a perception change disappeared from the simulation digest")
	}
}
