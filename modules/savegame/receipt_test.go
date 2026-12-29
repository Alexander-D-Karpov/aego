package savegame

import (
	"testing"

	"go.akarpov.ru/aego/modules/savegame/save"
)

func TestWriteReceiptLifetime(t *testing.T) {
	s := &Service{m: New()}
	if id, err := s.RequestWrite("../outside"); err == nil || id != 0 || len(s.reqs) != 0 {
		t.Fatal("queued an invalid slot")
	}
	ids := make([]int64, len(s.writes))
	for i := range ids {
		id, err := s.RequestWrite("radio")
		if err != nil || id <= 0 || s.WriteStatus(id) != "pending" {
			t.Fatal(i, id, err)
		}
		ids[i] = id
	}
	if _, err := s.RequestWrite("radio"); err == nil || len(s.reqs) != len(ids) {
		t.Fatal("overwrote an outstanding ticket")
	}
	s.completeWrite(ids[4], "failed")
	s.completeWrite(ids[4], "saved")
	if s.WriteStatus(ids[4]) != "failed" {
		t.Fatal("duplicate result changed the outcome")
	}
	s.completeWrite(ids[7], "saved")
	next, err := s.RequestWrite("radio")
	if err != nil || s.WriteStatus(ids[4]) != "expired" || s.WriteStatus(ids[7]) != "saved" || s.WriteStatus(next) != "pending" {
		t.Fatal("evicted the wrong write", err)
	}

	key := s.Keyframer().Capture(nil)
	s.Keyframer().Restore(key)
	newer, err := s.RequestWrite("radio")
	s.completeWrite(next, "saved")
	if err != nil || s.WriteStatus(next) != "expired" || s.WriteStatus(newer) != "pending" {
		t.Fatal("old completion crossed seek", err)
	}
	for _, r := range s.reqs[:len(s.reqs)-1] {
		if r.ticket != 0 {
			t.Fatal("restored a live I/O ticket")
		}
	}
	other := &Service{m: s.m}
	if other.WriteStatus(newer) != "expired" {
		t.Fatal("another world can see this write")
	}
}

func TestWriteReceiptOnErrorAndInterruption(t *testing.T) {
	s := &Service{m: New()}
	id, err := s.RequestWrite("radio")
	if err != nil {
		t.Fatal(err)
	}
	s.Flush()
	r, rev := s.m.Last()
	if rev != 1 || r.Err == nil || s.WriteStatus(id) != "failed" {
		t.Fatal("no storage should report failure", r, rev)
	}
	s.reqs = []request{{slot: "radio", kind: reqLoad}}
	id, err = s.RequestWrite("another")
	if err != nil {
		t.Fatal(err)
	}
	s.Flush()
	if s.WriteStatus(id) != "cancelled" {
		t.Fatal("interrupted save left pending")
	}
}

func TestSaveWriteFinishesAfterStore(t *testing.T) {
	m := New()
	st := save.NewMemoryStore()
	err := st.WriteGame("radio", &save.Doc{Meta: save.Meta{Counter: 11}})
	if err != nil {
		t.Fatal(err)
	}
	at := 0
	m.encode(st, "radio", &save.Doc{Meta: save.Meta{Counter: 12}}, func(err error) {
		if err != nil {
			t.Fatal(err)
		}
		if saved, e := st.Load("radio"); e != nil || saved.Meta.Counter != 12 {
			t.Fatal("reported completion before replacement", e)
		}
		at++
	})
	if at != 1 {
		t.Fatal("completion count", at)
	}
}
