package dialogue

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"go.akarpov.ru/aego/format/aetext"
)

func TestRouteReplay(t *testing.T) {
	g := program(t, exchange)
	trials := []Trial{
		{Entry: "main", Player: 2},
		{Entry: "main", Player: 2, Globals: []aetext.Field{{Name: "player.2.fuses", Value: aetext.Int(0)}}},
	}
	find := func() Report {
		report, err := g.Explore(trials, 27, 48)
		if err != nil || report.DeadEnd != nil || report.Truncated || len(report.Finals) != 3 || !slices.Contains(report.Conditions, "buy.enabled=false") || !slices.Contains(report.Conditions, "buy.enabled=true") {
			t.Fatal(report, err)
		}
		return report
	}
	report := find()
	if !reflect.DeepEqual(report, find()) {
		t.Fatal("non-reproducible route traversal")
	}
	modified := program(t, strings.Replace(exchange, `id="pay"`, `id="another"`, 1))
	for _, route := range report.Finals {
		trial := trials[route.Trial]
		run, n, err := g.Replay(trial, route.Steps)
		if err != nil || n != len(route.Steps) || run.Result() != route.Result {
			t.Fatal(n, route, err)
		}
		if route.Result == "late" {
			continue
		}
		run, n, err = modified.Replay(trial, route.Steps)
		if err == nil || n != 0 || run.Node() != "ask" || !strings.Contains(err.Error(), "pay") {
			t.Fatal("missing divergence", err)
		}
	}
	limited, err := g.Explore(trials, 27, 1)
	if err != nil || !limited.Truncated || limited.Expanded > 1 || len(limited.Missing) == 0 {
		t.Fatal("budget", limited)
	}
}

func TestSameNodeDifferentState(t *testing.T) {
	source := `dialogue version=1{
 variables=[{scope="session" type="int" name="index" default=0}]
 entry id="start"{name="main" next={id="open" to="choice"}}
 choice id="choice"{fallback={id="exit" to="end"}
 option id="repeat"{text="try" next={id="inc" to="bump"}}
 option id="finish"{text="stop" visible={var="index" op="ge" value=2} next={id="done" to="end"}}
 }
 add id="bump"{var="index" value=1 next={id="return" to="choice"}}
 end id="end"{result="pass"}
 }`
	trial := []Trial{{Entry: "main"}}
	g := program(t, source)
	report, err := g.Explore(trial, 10, 8)
	if err != nil || !report.Truncated || len(report.Finals) != 1 || len(report.Finals[0].Steps) != 3 {
		t.Fatal(report, err)
	}
	broken := strings.Replace(source, "default=0", "default=9223372036854775806", 1)
	report, err = program(t, broken).Explore(trial, 99, 8)
	if err != nil || report.DeadEnd == nil || len(report.DeadEnd.Steps) != 2 || !strings.Contains(report.DeadEnd.Issue, "overflow") {
		t.Fatal(report, err)
	}
}
