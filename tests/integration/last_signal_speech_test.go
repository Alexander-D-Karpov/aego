package integration

import (
	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/modules/savegame/save"
	"strings"
	"testing"
	"time"

	access "go.akarpov.ru/aego/contracts/accessibility"
	"go.akarpov.ru/aego/contracts/voiceover"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/modules/gameui"
	"go.akarpov.ru/aego/modules/narrative"
	"go.akarpov.ru/aego/modules/savegame"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/platform/headless"
	raw "go.akarpov.ru/aego/platform/input"
)

type relaySpeech struct {
	pending, spoken []access.Announcement
}

func (r *relaySpeech) Speak(a access.Announcement) {
	r.pending = append(r.pending, a)
	r.spoken = append(r.spoken, a)
}
func (r *relaySpeech) Stop() { r.pending = nil }

func TestDialogueAccessiblePlayback(t *testing.T) {
	for _, mode := range []string{"recording", "reader"} {
		t.Run(mode, func(t *testing.T) {
			isolatedReadingProfile(t)
			app := openAt(t, copyExample(t, "last-signal"))
			store := save.NewMemoryStore()
			app.Engine.SetService(persistence.StoreID, store)
			w := app.Engine.MainWorld()
			host, story := gameui.Of(w), narrative.Of(w)
			if mode == "reader" {
				w.RemoveService(voiceover.ServiceID)
			}
			reader := &relaySpeech{}
			host.SetSpeech(reader)
			tx := app.Settings.Begin()
			if err := tx.SetID("narrative.rate", schema.Int64(5)); err != nil {
				t.Fatal(err)
			}
			if err := tx.Apply(); err != nil {
				t.Fatal(err)
			}
			step := func(count int) {
				t.Helper()
				for range count {
					if !app.Engine.Step(app.Driver()) || len(app.Scripts.Faults()) > 0 {
						t.Fatal(app.Engine.Err(), app.Scripts.Faults())
					}
				}
			}
			el := func(id string) gameui.ElementInfo { return hudElement(t, app, "Receiver", id) }
			tap := func(id string) {
				t.Helper()
				pt, err := host.ClickPoint(gameui.Address{Element: el(id).Element.String()})
				if err != nil {
					t.Fatal(id, err)
				}
				for _, ev := range []platform.EventKind{platform.EvMouseDown, platform.EvMouseUp} {
					app.Engine.Platform().(*headless.Platform).Push(platform.Event{Kind: ev, Mouse: raw.MouseEvent{Button: raw.MouseLeft, Pos: pt}})
					step(1)
				}
				step(5)
			}
			const sentence = "No power at the airlock. Can you restart both relays?"
			step(5)
			host.SetReducedMotion(true)
			if len(reader.pending) == 0 {
				t.Fatal("no initial speech for focus")
			}
			tap("0009")
			if !el("0033").Visible || el("0032").Style.Sprite.String() != "15d10000000000000000000000000002" || el("0008").Text != sentence {
				t.Fatalf("line start %v, %q", el("0032").Style.Sprite, el("0008").Text)
			}
			for range 20 {
				step(1)
				if mode == "recording" {
					if !story.Voiced(0) || len(reader.pending) != 0 {
						t.Fatalf("overlapping recorded speech: playing=%t queue=%v", story.Voiced(0), reader.pending)
					}
				} else if story.Voiced(0) || len(reader.pending) != 1 || reader.pending[0] != (access.Announcement{Player: 0, Language: "en", Reason: "dialogue", Text: sentence}) {
					t.Fatalf("expected only the full sentence: %v", reader.pending)
				}
			}
			step(80)
			if !el("0033").Visible || el("0032").Style.Sprite.String() != "15d10000000000000000000000000001" {
				t.Fatal("expression change or rate", el("0032").Style.Sprite)
			}
			tap("0033")
			if el("0033").Visible || !el("0009").Focus[0] {
				t.Fatal("reveal failed")
			}
			tap("0009")
			if !el("0010").Focus[0] || story.Voiced(0) {
				t.Fatal("choice focus/voice")
			}
			count := 0
			for _, a := range reader.spoken {
				if a.Reason == "dialogue" {
					count++
				}
			}
			if (mode == "recording" && count != 0) || (mode == "reader" && count != 1) {
				t.Fatal(reader.spoken)
			}
			exampleKey(app, raw.KeyRight)
			step(2)
			last := reader.spoken[len(reader.spoken)-1]
			if !el("0011").Focus[0] || last.Reason != "focus" || last.Text != "Not yet" {
				t.Fatal("answer not announced", reader.spoken)
			}
			tap("0010")
			if !el("0032").Style.Sprite.IsZero() {
				t.Fatal("old face after conversation")
			}
			snapshot := func() [4]int64 {
				var values [4]int64
				for i, key := range []string{"coins", "rewardCount", "relayMask", "attempt"} {
					v, ok := savegame.Of(w).Global(key)
					if !ok {
						t.Fatal(key)
					}
					values[i] = v.Int
				}
				return values
			}
			before := snapshot()
			if before != [4]int64{7, 0, 0, 1} {
				t.Fatal(before)
			}
			for i := range 3 {
				want := sentence
				if i == 2 {
					tap("0004")
					until := time.Now().Add(4 * time.Second)
					for !el("0005").Enabled && time.Now().Before(until) {
						step(1)
						time.Sleep(time.Millisecond)
					}
					if !store.Exists("receiver") || !el("0005").Enabled {
						t.Fatal("cannot load journal")
					}
					tap("0015")
					if snapshot()[2] != 1 {
						t.Fatal("relay did not change")
					}
					previous := app.Scene
					tap("0005")
					if previous == app.Scene {
						t.Fatal("did not change scene on load")
					}
					w = app.Engine.MainWorld()
					host = gameui.Of(w)
					host.SetSpeech(reader)
					tap("0003")
					if host.Language() != "ru" {
						t.Fatal(host.Language())
					}
					want = "Шлюз обесточен. Перезапустишь оба ретранслятора?"
				}
				tap("0027")
				if !el("0030").Focus[0] {
					t.Fatal("history not focused")
				}
				exampleKey(app, raw.KeyEnd)
				step(2)
				last = reader.spoken[len(reader.spoken)-1]
				if !strings.Contains(last.Text, want) {
					t.Fatalf("last history row was not read: %v", last)
				}
				tap("0031")
				if after := snapshot(); before != after || host.ModalOpen() {
					t.Fatal("history changed game", before, after)
				}
			}
		})
	}
}
