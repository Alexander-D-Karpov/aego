package integration

import (
	"testing"

	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine/recorder"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/modules/savegame"
	"go.akarpov.ru/aego/modules/savegame/save"
	"go.akarpov.ru/aego/sdk"
)

type externalReward struct {
	reply                     func() (int64, error)
	clip                      ids.AssetID
	polls, payments, restored int
	issue                     error
}

func (*externalReward) Info() sdk.ModuleInfo {
	return sdk.ModuleInfo{ID: "game.orders", Version: "1.0"}
}
func (x *externalReward) Register(r *sdk.Registry) error {
	return sdk.RegisterSystem(r, sdk.SystemDesc{ID: "game.orders.resolve", Phase: sdk.PhaseUpdate, Scope: sdk.ScopePlay, System: x})
}

func (x *externalReward) Run(c *sdk.Context) {
	if c.Frame != 6 || x.issue != nil {
		return
	}
	w := c.World
	game := savegame.Of(w)
	if w.Replaying() {
		x.restored++
	}
	if !game.Exists("offer") {
		return
	}
	amount, err := w.External("shop.reply/42", func() (int64, error) {
		x.polls++
		if x.reply != nil {
			return x.reply()
		}
		return 15, nil
	})
	if err != nil {
		x.issue = err
		return
	}
	if _, err := w.External("shop.issue/42", func() (int64, error) { x.payments++; return 1, nil }); err != nil {
		x.issue = err
		return
	}
	if err := game.Delete("offer"); err != nil {
		x.issue = err
		return
	}
	if game.Exists("offer") {
		return
	}
	coins, _ := game.Global("coins")
	x.issue = game.ApplyFacts([]aetext.Field{{Name: "coins", Value: aetext.Int(coins.Int + amount)}})
	if x.issue == nil && !x.clip.IsZero() {
		audio.Of(w).Music(x.clip, 0)
		x.issue = game.Save("receipt")
	}
	w.Recorder.Add(recorder.Gameplay, ids.NodeID{}, ids.NodeID{}, "earned", "")
}

func TestRewindExternalResultsAndSlot(t *testing.T) {
	orders := new(externalReward)
	s, pc := rewindSessionAt(t, copyExample(t, "scriptreload"), 0, orders)
	pc.SetKeyEvery(60)
	store := save.NewMemoryStore()
	s.Host.Engine.SetService(persistence.StoreID, store)
	if err := store.Write("offer", []byte("live"), nil); err != nil {
		t.Fatal(err)
	}
	check := func(want int64) {
		t.Helper()
		coins, _ := savegame.Of(pc.World()).Global("coins")
		if orders.issue != nil || coins.Int != want || orders.payments != 1 || orders.polls != 1 {
			t.Fatalf("coins %d orders %+v timeline %+v", coins.Int, orders, pc.Timeline())
		}
	}
	for range 12 {
		pc.Tick(1.0 / 60)
	}
	check(15)
	if store.Exists("offer") {
		t.Fatal("live delete failed")
	}
	for i := 0; i < 2; i++ {
		if i == 1 {
			if err := store.Write("offer", []byte("future"), nil); err != nil {
				t.Fatal(err)
			}
		}
		if err := pc.Seek(1); err != nil {
			t.Fatal(err)
		}
		check(0)
		pc.Recorder().BreakOn(recorder.Bit(recorder.Gameplay), "earned")
		if err := pc.Seek(7); err != nil {
			t.Fatal(err)
		}
		check(15)
		if _, ok := pc.Recorder().Tripped(); ok {
			t.Fatal("break during seek")
		}
		events := pc.Recorder().Snapshot(nil)
		found := false
		for _, e := range events {
			if e.Name == "earned" && e.Replayed {
				found = true
			}
		}
		if !found || orders.restored != i+1 {
			t.Fatal(events, orders.restored)
		}
	}
	if data, err := store.Read("offer"); err != nil || string(data) != "future" {
		t.Fatal("replay changed newer save", err)
	}
	if err := pc.Seek(1); err != nil {
		t.Fatal(err)
	}
	pc.Pause()
	for range 9 {
		pc.Tick(1.0 / 60)
	}
	if store.Exists("offer") || orders.polls != 2 || orders.payments != 2 {
		t.Fatalf("branch did not run new live input: %+v", orders)
	}
}
