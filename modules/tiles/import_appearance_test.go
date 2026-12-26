package tiles

import (
	"testing"

	"go.akarpov.ru/aego/core/mathx"
)

func TestImportAppearanceThreeWay(t *testing.T) {
	tm := DefaultTilemap2D()
	tm.Origin = mathx.V2(3, 5)
	grid := GridSpec{CellSize: mathx.V2(16, 16)}
	var first ReimportDiff
	base, err := first.mergeAppearance(nil, grid, true, .5, mathx.White, &tm)
	if err != nil || base == nil || first.HasConflicts() || len(first.PropertyEdits) != 1 || first.PropertyEdits[0].Field != "opacity" {
		t.Fatalf("first import: %+v %v", first, err)
	}
	tm.Opacity = .75
	var second ReimportDiff
	next, err := second.mergeAppearance(base, grid, true, .5, mathx.White, &tm)
	if err != nil || *next != *base || second.HasConflicts() || len(second.PropertyEdits) != 0 {
		t.Fatal("unchanged source overwrites local appearance", second, err)
	}
	var third ReimportDiff
	_, err = third.mergeAppearance(base, grid, false, .5, mathx.White, &tm)
	if err != nil || len(third.PropertyConflicts) != 1 || !third.HasConflicts() {
		t.Fatal("missing conflict", third, err)
	}
	conflict := third.PropertyConflicts[0]
	if conflict.Field != "opacity" || conflict.Previous != "0.5" || conflict.Local != "0.75" || conflict.Value.AsFloat() != 0 {
		t.Fatalf("unusable conflict preview %+v", conflict)
	}
	tm.Opacity = .5
	var clear ReimportDiff
	n, err := clear.mergeAppearance(base, grid, true, 1, mathx.White, &tm)
	if err != nil || n != nil || len(clear.PropertyEdits) != 1 {
		t.Fatalf("restore neutral appearance: %+v %v", clear, err)
	}
	var invalid ReimportDiff
	if _, err := invalid.mergeAppearance(nil, grid, true, 1.1, mathx.White, &tm); err == nil {
		t.Fatal("invalid source opacity accepted")
	}
}
