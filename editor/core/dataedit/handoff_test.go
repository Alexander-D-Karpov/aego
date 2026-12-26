package dataedit

import (
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
)

func TestCheckHandoffWorkRejectsInvalidState(t *testing.T) {
	ctx := &context.Editor{Docs: &document.Manager{}}
	var missing *Service
	if missing.CheckHandoffWork(ctx) == nil {
		t.Fatal("accepted a missing service")
	}
	s := New(ctx)
	if s.CheckHandoffWork(nil) == nil || s.CheckHandoffWork(&context.Editor{Docs: ctx.Docs}) == nil {
		t.Fatal("accepted a missing or replaced context")
	}
	if s.CheckHandoffWork(ctx) != nil {
		t.Fatal("rejected an empty service")
	}
	id := ids.AssetID{Hi: 1, Lo: 2}
	s.docs[id] = nil
	if s.CheckHandoffWork(ctx) == nil {
		t.Fatal("accepted a missing data model")
	}
	s.docs[id] = &Doc{ID: id, Path: "asset.aedata"}
	if s.CheckHandoffWork(ctx) == nil {
		t.Fatal("accepted an incomplete data model")
	}
	delete(s.docs, id)
	s.tables[id] = nil
	if s.CheckHandoffWork(ctx) == nil {
		t.Fatal("accepted a missing table model")
	}
	s.tables[id] = &Table{ID: id, Path: "asset.aetable"}
	if s.CheckHandoffWork(ctx) == nil {
		t.Fatal("accepted an incomplete table model")
	}
}
