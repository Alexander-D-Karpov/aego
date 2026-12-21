package story

import (
	"bytes"
	"testing"
)

func TestListen(t *testing.T) {
	s := fixture(t)
	c := settings{Lesson: "mix", Language: "en", Listener: -2, Send: 100}
	x, err := s.audition(c)
	if err != nil {
		t.Fatal(err)
	}
	first, err := x.render(c)
	if err != nil || first.Wet != 0 || first.Zone != "" || first.Peak <= 0 {
		t.Fatal(first.Peak, first.Wet, first.Zone, err)
	}
	c.Listener = 2
	for range 6 {
		_, err = x.render(c)
		if err != nil {
			t.Fatal(err)
		}
	}
	next, err := x.render(c)
	if err != nil || next.Zone != "tunnel" || next.Wet == 0 || next.Gain != first.Gain {
		t.Fatal(next.Wet, next.Zone, next.Gain, err)
	}
	c.Snapshot = true
	for range 6 {
		if _, err = x.render(c); err != nil {
			t.Fatal(err)
		}
	}
	bus, _ := x.host.Mixer().Bus("sfx")
	if level := x.host.Mixer().BusGain(bus); level > .13 {
		t.Fatal(level)
	}
	c = settings{Lesson: "music", Language: "ru", Section: "watch", Bar: true}
	x, err = s.audition(c)
	if err != nil {
		t.Fatal(err)
	}
	control, err := s.audition(c)
	if err != nil {
		t.Fatal(err)
	}
	base, err := control.render(c)
	if err != nil {
		t.Fatal(err)
	}
	playing, err := x.render(c)
	if err != nil || !bytes.Equal(base.Sound, playing.Sound) || playing.Section != "watch" || playing.Peak <= 0 {
		t.Fatal(playing.Section, playing.Peak, err)
	}
	off, err := control.render(c)
	if err != nil {
		t.Fatal(err)
	}
	c.Stem = true
	stem, err := x.render(c)
	if err != nil || stem.Frame != 8192 || bytes.Equal(stem.Sound, off.Sound) {
		t.Fatal(stem.Section, stem.Frame, err)
	}
	c.Section = "alarm"
	for range 25 {
		part, err := x.render(c)
		if err != nil || part.Transition != 96000 || ((part.Frame < 96000) != (part.Section == "watch")) {
			t.Fatal(part.Section, part.Transition, part.Frame, part.Route, err)
		}
	}
}
