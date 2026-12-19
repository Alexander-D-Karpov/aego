package clock

import "testing"

func TestIndependentPausesHonorCurrentPlan(t *testing.T) {
	for _, seconds := range []float64{0, .1} {
		c := NewTime(Config{})
		plan := c.Begin(seconds)
		if seconds > 0 && plan.Steps < 2 {
			t.Fatal(plan)
		}
		c.SetScale(.25)
		menu := c.AcquirePause()
		settings := c.AcquirePause()
		c.SetPaused(true)
		if menu == 0 || settings == menu || c.PlannedSteps() != plan.Steps {
			t.Fatal(plan)
		}
		for range plan.Steps {
			c.BeginTick()
		}
		c.FinishTicks(plan.Steps)
		tick := c.Tick()
		if tick != uint64(plan.Steps) || !c.ReleasePause(menu) || c.ReleasePause(menu) {
			t.Fatal(tick)
		}
		c.SetPaused(false)
		if p := c.Begin(.1); !p.Paused || p.Steps != 0 || p.Update {
			t.Fatal(p)
		}
		c.StepFixed()
		if p := c.Begin(.1); p.Steps != 1 || p.Update {
			t.Fatal(p)
		}
		c.BeginTick()
		c.FinishTicks(1)
		if c.Tick() != tick+1 || c.Begin(.1).Steps != 0 {
			t.Fatal(c.Tick())
		}
		c.SetPaused(true)
		var snap TimeState
		c.Capture(&snap)
		if !c.ReleasePause(settings) || !c.Paused() {
			t.Fatal("manual pause lost")
		}
		c.Restore(&snap)
		if c.PauseCount() != 1 || !c.ReleasePause(settings) {
			t.Fatal("lost token on restore")
		}
		c.SetPaused(false)
		if p := c.Begin(.1); p.Paused || !p.Update || c.Scale() != .25 {
			t.Fatal(p)
		}
	}
}

func TestPauseBudget(t *testing.T) {
	c := NewTime(Config{})
	var tokens [MaxPauses]PauseToken
	for i := range tokens {
		tokens[i] = c.AcquirePause()
	}
	if c.AcquirePause() != 0 || c.ReleasePause(0) {
		t.Fatal("pause token overflow")
	}
	for _, token := range tokens {
		if !c.ReleasePause(token) {
			t.Fatal("lost pause")
		}
	}
	if c.Paused() {
		t.Fatal("stuck pause")
	}
}
