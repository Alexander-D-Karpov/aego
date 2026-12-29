package stats

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestDiagnosticsConsent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls []Summary
		cancelled := false
		d := NewDiagnostics("0.16.0-secret", "/private/?token=secret", func(ctx context.Context, b Summary) error {
			calls = append(calls, b)
			switch len(calls) {
			case 1:
				return errors.New("private transport failure")
			case 2:
				<-ctx.Done()
				cancelled = true
				return ctx.Err()
			case 3:
				panic("receiver panic")
			}
			return nil
		})
		defer d.Clear()
		tick := func() { time.Sleep(time.Minute); synctest.Wait() }
		d.Count(Launch)
		tick()
		if len(calls) != 0 {
			t.Fatal("traffic before consent")
		}
		t.Log("metrics disabled checked")
		grant := func() {
			if err := d.Share(true); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
		}
		grant()
		tick()
		if len(calls) != 0 {
			t.Fatal("sent history")
		}
		d.Duration(Load, 1234*time.Microsecond)
		tick()
		_, st := d.Snapshot()
		if st.Failed != 1 || len(calls) != 1 || len(calls[0].Rows) != 1 || calls[0].Rows[0] != (Measurement{Code: "load", Count: 1, Unit: "us", Max: 1234, Sum: 1234}) {
			t.Fatal(st, calls)
		}
		t.Log("metrics approved checked")
		d.Count(ScriptFault)
		tick()
		if len(calls) != 2 {
			t.Fatal("delivery missing")
		}
		for range 100000 {
			d.Count(CacheHit)
		}
		local, st := d.Snapshot()
		if len(local.Rows) != 4 || !st.Busy || local.Rows[3].Count != 100000 {
			t.Fatal(st, local)
		}
		out, _ := json.Marshal(local)
		if strings.Contains(string(out), "private") || strings.Contains(string(out), "secret") || local.Game != "unknown" || local.Engine != "0.16.0" {
			t.Fatal(string(out))
		}
		t.Log("metrics offline checked")
		if err := d.Share(false); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if !cancelled || d.pending != (window{}) {
			t.Fatal("revocation did not clear or cancel")
		}
		d.Count(ImportRetry)
		tick()
		grant()
		tick()
		if len(calls) != 2 {
			t.Fatal("delivered stale metrics")
		}
		t.Log("metrics revoked checked")
		d.Count(Launch)
		tick()
		if _, st := d.Snapshot(); st.Failed != 2 || st.Busy {
			t.Fatal(st)
		}
		d.Enable(false)
		before, _ := d.Snapshot()
		d.Count(Panic)
		tick()
		after, st := d.Snapshot()
		if st.Sharing || len(after.Rows) != len(before.Rows) || len(calls) != 3 || d.Share(true) == nil {
			t.Fatal("disable failed")
		}
		d.Clear()
		if r, st := d.Snapshot(); len(r.Rows) != 0 || st.Failed != 0 {
			t.Fatal(r, st)
		}
		t.Log("metrics clear checked")
	})
}

func TestDiagnosticsBounds(t *testing.T) {
	d := NewDiagnostics("0.16.0", "0.15.0", nil)
	if d.Share(true) == nil {
		t.Fatal("consent without project receiver")
	}
	d.Count(255)
	d.Count(Load)
	d.Duration(Launch, time.Second)
	d.Duration(Load, -time.Second)
	d.Duration(Load, 2*time.Hour)
	if s, _ := d.Snapshot(); len(s.Rows) != 1 || s.Rows[0].Max != 3600000000 || s.Rows[0].Count != 1 {
		t.Fatal(s)
	}
	if n := testing.AllocsPerRun(250, func() { d.Duration(FrameWork, time.Millisecond) }); n != 0 {
		t.Fatal(n)
	}
}
