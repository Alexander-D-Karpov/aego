package scene

import (
	"errors"
	"testing"
)

func TestPreparedEditPreservesHandlesAndDefersNotification(t *testing.T) {
	s := newScene(t)
	h := s.Create(s.Root(), "Player")
	Add[Health](s, h).Max = 10
	s.Flush()
	store := s.Store[Health]()
	var events int
	s.Events().Subscribe(func(Event) { events++ })
	stage, err := s.PrepareEdit(func(d *Scene) error {
		hp, _ := Get[Health](d, h)
		hp.Max = 20
		Add[Tag](d, d.Create(h, "Sensor")).Name = "Visible"
		return nil
	})
	if err != nil || !stage.Current() || events != 0 || store.Data()[0].Max != 10 || !s.Child(h, "Sensor").IsZero() {
		t.Fatalf("staging modified live scene: %v", err)
	}
	notify := stage.Publish()
	sensor := s.Child(h, "Sensor")
	tag, ok := Get[Tag](s, sensor)
	if events != 0 || s.Store[Health]() != store || store.Data()[0].Max != 20 || !ok || tag.Name != "Visible" || stage.Current() {
		t.Fatal("invalid scene publication")
	}
	notify()
	if events != 1 {
		t.Fatalf("notifications: %d", events)
	}
}

func TestPreparedEditFailureAndStaleness(t *testing.T) {
	s := newScene(t)
	fail := errors.New("invalid placement")
	stage, err := s.PrepareEdit(func(d *Scene) error { d.Create(d.Root(), "Draft"); return fail })
	if !errors.Is(err, fail) || stage != nil || !s.Child(s.Root(), "Draft").IsZero() {
		t.Fatal("failed draft applied")
	}
	stage, err = s.PrepareEdit(func(d *Scene) error { d.Create(d.Root(), "Draft"); return nil })
	if err != nil {
		t.Fatal(err)
	}
	s.Create(s.Root(), "Later")
	if stage.Current() {
		t.Fatal("draft survived concurrent edit")
	}
}
