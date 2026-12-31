package sequence

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"testing"

	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/format/aetext"
)

func TestRehearsalAirlock(t *testing.T) {
	p := airlock(t)
	db := fresh()
	before := maps.Clone(db.values)
	for _, answer := range []string{"", "typo", "open", "seal"} {
		route := Route{Answers: map[string]string{"question": answer}, Ready: map[string]bool{"enter": true}}
		cut, err := p.Rehearse(db.values, route)
		if err != nil {
			t.Fatal(err)
		}
		route.Answers["question"] = "invalid"
		_, err = cut.Seek(t.Context(), 7*media.Second)
		switch answer {
		case "":
			var d *Decision
			if !errors.As(err, &d) || d.At != 0 || d.ID != "question" || !slices.Equal(d.Options, []string{"open", "seal"}) {
				t.Fatal(err)
			}
		case "typo":
			if !errors.Is(err, ErrAnswer) {
				t.Fatal(err)
			}
		default:
			if err != nil || cut.State().Branch != answer {
				t.Fatal(err, cut.State())
			}
			value, _ := cut.Global("coins")
			if answer == "open" && value.Int != 12 || answer == "seal" && value.Int != 7 {
				t.Fatal(value)
			}
			if _, err = cut.Seek(t.Context(), media.Second); err != nil {
				t.Fatal(err)
			}
			if balance, _ := cut.Global("coins"); balance.Int != 7 {
				t.Fatal(balance)
			}
			if _, err = cut.Seek(t.Context(), p.Duration()); err != nil {
				t.Fatal(err)
			}
			if balance, _ := cut.Global("coins"); balance.Int != value.Int {
				t.Fatal(balance)
			}
			if cut.State().Phase != Completed {
				t.Fatal(cut.State())
			}
		}
		if !reflect.DeepEqual(db.values, before) {
			t.Fatal("modified caller", db.values)
		}
	}
	run, err := p.Rehearse(db.values, Route{Answers: map[string]string{"question": "open"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = run.Seek(t.Context(), p.Duration()); err == nil || run.State().Phase != Waiting {
		t.Fatal("request silently acknowledged", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = run.Seek(ctx, 0); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err = p.Rehearse(map[string]aetext.Value{"_sequence_foo": aetext.Bool(true)}, Route{}); err == nil {
		t.Fatal("receipt injected")
	}
}

func TestTakeInputsFollowAuthoredRoute(t *testing.T) {
	p := airlock(t)
	in := p.TakeInputs()
	if len(in.Choices) != 1 || in.Choices[0].ID != "question" || !slices.Equal(in.Choices[0].Options, []string{"open", "seal"}) ||
		!slices.Equal(in.Requests, []string{"enter"}) || !slices.Equal(in.Flags, []string{"unlocked", "gateOpen", "inYard"}) ||
		!slices.Equal(in.Globals, []string{"unlocked", "gateOpen", "coins", "rewardCount", "status"}) {
		t.Fatalf("unexpected offline controls %+v", in)
	}
	in.Choices[0].Options[0] = "oops"
	if p.TakeInputs().Choices[0].Options[0] != "open" {
		t.Fatal("prompt mutated linked choices")
	}
}
