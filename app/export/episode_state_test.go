//go:build aego_export_smoke && !js

package export

import (
	"bytes"
	"testing"

	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/input"
	"go.akarpov.ru/aego/modules/savegame"
	"go.akarpov.ru/aego/modules/savegame/save"
	"go.akarpov.ru/aego/runtime/player"
)

func TestEpisodeSavedState(t *testing.T) {
	base, next, _ := episodeVersions(t, "single")
	changed := changedEpisodeCode(t, "single")
	open := func(e episode) *player.Player {
		t.Helper()
		game, err := player.Open(player.Config{Headless: true, Data: e.dir, NoProfile: true, Logger: log.Nop(), Seed: 42, FrameTime: 1.0 / 60})
		if err != nil {
			t.Fatal(err)
		}
		set := game.Engine.MainWorld().ContentSet()
		if !set.Valid() || set.Generation != e.Generation {
			game.Close()
			t.Fatal("missing mounted package identity", set)
		}
		return game
	}
	store := save.NewMemoryStore()
	game := open(base)
	world := game.Engine.MainWorld()
	src := input.Of(world)
	src.Record(input.RecordMeta{Project: base.Project, Seed: 42, FixedHz: 60})
	if !game.Step() {
		t.Fatal(game.Engine.Err())
	}
	recording, err := src.FinishRecording()
	if err != nil {
		t.Fatal(err)
	}
	doc, err := savegame.Of(world).Capture("journey")
	if err != nil {
		t.Fatal(err)
	}
	doc.Global = append(doc.Global, aetext.Field{Name: "proof", Value: aetext.Int(42)})
	if err := store.WriteGame("journey", doc); err != nil {
		t.Fatal(err)
	}
	game.Close()
	for _, e := range []episode{base, next, changed} {
		t.Run(e.Revision[:8], func(t *testing.T) {
			dest := open(e)
			defer dest.Close()
			w := dest.Engine.MainWorld()
			s := savegame.Of(w)
			prior, err := store.Load("journey")
			if err != nil || prior.Meta.Content.Generation != base.Generation {
				t.Fatal("save identity", err)
			}
			err = s.Apply(prior)
			value, ok := s.Global("proof")
			if e == changed {
				if err == nil || ok {
					t.Fatal("changed script loaded previous save", err)
				}
				replacement, err := s.Capture("journey")
				if err != nil {
					t.Fatal(err)
				}
				if err = store.WriteGame("journey", replacement); err == nil {
					t.Fatal("incompatible overwrite")
				}
				if raw, err := store.Read("journey"); err != nil || !bytes.Equal(raw, save.Encode(doc)) {
					t.Fatal("lost original save", err)
				}
			} else if err != nil || !ok || value.Int != 42 {
				t.Fatal("compatible save failed", value, err)
			}
			svc := input.Of(w)
			_, err = svc.Replay(recording)
			if (err == nil) != (e == base) || svc.Replaying() != (e == base) {
				t.Fatal("wrong replay decision", err)
			}
		})
	}
}
