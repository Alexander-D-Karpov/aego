//go:build !js

package integration

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"go.akarpov.ru/aego/app/edit"
	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/modules/savegame"
	"go.akarpov.ru/aego/modules/savegame/save"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/project"
)

// Count durable output even when a duplicate write would have identical bytes.
type receiptStore struct {
	platform.UserFS
	writes atomic.Int32
	saved  chan struct{}
}

func (s *receiptStore) WriteFile(path string, data []byte) error {
	err := s.UserFS.WriteFile(path, data)
	if err == nil && filepath.Base(path) == "receipt"+save.Ext {
		if s.writes.Add(1) == 1 {
			close(s.saved)
		}
	}
	return err
}

func TestSignalRewardReplay(t *testing.T) {
	if dir, fps := readReplayRequest(t); dir != "" {
		verifySignalReceipt(t, dir, fps, true)
		return
	}
	for _, fps := range []int{30, 60, 144} {
		t.Run(strconv.Itoa(fps), func(t *testing.T) {
			dir := copyExample(t, "last-signal")
			if !t.Run("same-process", func(t *testing.T) { verifySignalReceipt(t, dir, fps, false) }) {
				return
			}
			t.Run("fresh-process", func(t *testing.T) {
				runReplayChild(t, dir, fps, "receipt replayed")
			})
		})
	}
}

func verifySignalReceipt(t *testing.T, dir string, fps int, fresh bool) {
	p, err := project.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	clip, err := ids.ParseAssetID("15f20000000000000000000000000002")
	if err != nil {
		t.Fatal(err)
	}
	const initial, reward = 7, 15
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/offer/42" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, strconv.Itoa(reward))
	}))
	defer server.Close()
	// Only the completed reply crosses the simulation boundary.
	var reply []byte
	if !fresh {
		client := server.Client()
		client.Timeout = 4 * time.Second
		res, err := client.Get(server.URL + "/offer/42")
		if err != nil {
			t.Fatal(err)
		}
		reply, err = io.ReadAll(io.LimitReader(res.Body, 32))
		res.Body.Close()
		if err != nil || res.StatusCode != http.StatusOK {
			t.Fatal(err, res.StatusCode)
		}
	}
	orders := &externalReward{clip: clip, reply: func() (int64, error) {
		if reply == nil {
			return 0, errors.New("no live reply in playback")
		}
		return strconv.ParseInt(string(reply), 10, 64)
	}}
	s, err := edit.Open(p, edit.Config{Headless: true, NoWatch: true, Logger: log.Nop()}, orders)
	if err != nil {
		t.Fatal(err)
	}
	fs := &receiptStore{UserFS: platform.UserFiles(), saved: make(chan struct{})}
	store := save.NewStoreFS(t.TempDir(), fs)
	s.Engine.SetService(persistence.StoreID, store)
	s.Step()
	pc := s.App.Play()
	wantLive := 1
	if fresh {
		wantLive = 0
	}
	defer func() {
		s.Close()
		if n := int(fs.writes.Load()); n != wantLive {
			t.Errorf("committed %d receipts, expected %d", n, wantLive)
		}
	}()
	check := func(want int64) {
		t.Helper()
		coins, _ := savegame.Of(pc.World()).Global("coins")
		if orders.issue != nil || int(requests.Load()) != wantLive || orders.polls != wantLive || orders.payments != wantLive || coins.Int != want {
			t.Fatalf("coins=%d, orders=%+v", coins.Int, orders)
		}
	}
	m := audio.ModuleOf(s.Engine).Mixer()
	if m == nil {
		t.Fatal("test requires a mixer")
	}
	out := make([]float32, 2*(int(audio.OwnerFade*float64(m.SampleRate()))+1024))
	checkLoop := func() {
		t.Helper()
		m.Mix(out)
		m.Mix(out[:128])
		sound := audio.Of(pc.World())
		n := 0
		sound.EachVoice(func(v audio.VoiceInfo) {
			if v.Clip == clip && v.Loop && v.Bus == audio.BusMusic {
				n++
			}
		})
		if n != 1 || m.Active() != 1 || sound.LoopPosition().Clip != clip || !sound.Playing(sound.CurrentMusic()) {
			t.Fatalf("loops=%d active=%d position=%+v", n, m.Active(), sound.LoopPosition())
		}
	}
	const frames = 16
	path := filepath.Join(dir, "order.aereplay")
	if !fresh {
		if err := store.Write("offer", []byte("live"), nil); err != nil {
			t.Fatal(err)
		}
		if err := pc.StartProject(); err != nil {
			t.Fatal(err)
		}
		for range frames {
			pc.Tick(1 / float64(fps))
		}
		pc.Pause()
		check(initial + reward)
		checkLoop()
		select {
		case <-fs.saved:
		case <-time.After(4 * time.Second):
			t.Fatal("live save never finished")
		}
		receipt, err := store.Read("receipt")
		if err != nil {
			t.Fatal(err)
		}
		doc, err := save.Decode(receipt, "receipt")
		if err != nil {
			t.Fatal(err)
		}
		credited := false
		for _, f := range doc.Global {
			if f.Name == "coins" && f.Value.Int == initial+reward {
				credited = true
			}
		}
		if !credited {
			t.Fatal("receipt missing updated balance")
		}
		if store.Exists("offer") {
			t.Fatal("offer not consumed")
		}
		raw, err := pc.SaveTape()
		if err != nil {
			t.Fatal(err, pc.Timeline())
		}
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		pc.Stop()
		reply = nil
	}
	if err := store.Write("offer", []byte("future"), nil); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := pc.OpenTape(raw); err != nil {
		t.Fatal(err, pc.Timeline())
	}
	check(initial + reward)
	checkLoop()
	for range 2 {
		if err := pc.Seek(1); err != nil {
			t.Fatal(err)
		}
		check(initial)
		if err := pc.Seek(frames); err != nil {
			t.Fatal(err)
		}
		check(initial + reward)
		checkLoop()
	}
	if orders.restored != 3 {
		t.Fatal("unexpected replay count", orders.restored)
	}
	if b, err := store.Read("offer"); err != nil || string(b) != "future" {
		t.Fatal("replay changed a newer slot", err)
	}
	t.Logf("receipt replayed at %d fps, reads=%d payments=%d writes=%d replay=%d", fps, orders.polls, orders.payments, fs.writes.Load(), orders.restored)
}
