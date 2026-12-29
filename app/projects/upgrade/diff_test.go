//go:build aego_export_smoke && !js

package upgrade

import (
	"fmt"
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/assembly"
	"go.akarpov.ru/aego/app/assembly/builtin"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/format/aetext"
)

type weatherSection struct{}
type weatherData struct{ distance, strength int64 }

func (weatherSection) Info() module.Info { return module.Info{ID: "weather"} }

func (weatherSection) Register(r *module.Registry) error {
	r.ProjectSection(module.SectionDesc[weatherData]{
		ID: "weather", Version: 2,
		Moves: []module.SectionMove{{From: "distance", To: "fog/distance"}},
		Migrate: func(n *aetext.Node, from, to int) error {
			d, found := n.Field("distance")
			strength, ok := n.Field("strength")
			if !found || !ok || strength.Kind != aetext.VBool || !strength.Bool {
				return fmt.Errorf("expected the old fog preset")
			}
			n.RemoveField("distance")
			n.RemoveField("obsolete")
			n.SetField("strength", aetext.Int(100))
			n.SetField("wind", aetext.Bool(false))
			fog := &aetext.Node{Head: "fog"}
			fog.SetField("distance", d)
			n.Blocks = append(n.Blocks, fog)
			return nil
		},
		Decode: func(n *aetext.Node, v *weatherData) error {
			fog := n.Block("fog", "")
			if fog == nil {
				return fmt.Errorf("missing fog")
			}
			x, _ := fog.Field("distance")
			y, _ := n.Field("strength")
			v.distance, v.strength = x.Int, y.Int
			return nil
		},
		Encode: func(v *weatherData, n *aetext.Node) {
			n.SetField("strength", aetext.Int(v.strength))
			n.SetField("wind", aetext.Bool(false))
			fog := &aetext.Node{Head: "fog"}
			fog.SetField("distance", aetext.Int(v.distance))
			n.Blocks = append(n.Blocks, fog)
		},
	})
	return nil
}

func checkDiff(t *testing.T, src string) {
	t.Helper()
	catalog := append(builtin.Default(), assembly.Entry{ID: "weather", New: func(assembly.Options) module.Module { return weatherSection{} }})
	pl, err := preview(t.Context(), src, catalog)
	if err != nil {
		t.Fatal(err)
	}
	if pl.Before == pl.After || pl.ID == "" || pl.BackupBytes == 0 || pl.CopyBytes == 0 {
		t.Fatal("unbound conversion")
	}
	var seen int
	for _, step := range pl.Steps {
		if step.ID != "weather" {
			continue
		}
		if step.From != 1 || step.To != 2 || step.Line < 1 || step.Owner != "weather" {
			t.Fatal(step)
		}
		for _, c := range step.Changes {
			switch c.Path {
			case "weather/fog/distance":
				if c.Kind != "move" || c.FromPath != "weather/distance" || c.Before != "42" || c.After != "42" {
					t.Fatal(c)
				}
			case "weather/strength":
				if c.Kind != "type" || c.BeforeType != "bool" || c.AfterType != "int" || c.Before != "true" || c.After != "100" {
					t.Fatal(c)
				}
			case "weather/obsolete":
				if c.Kind != "remove" || c.Before != "7" || c.After != "" {
					t.Fatal(c)
				}
			case "weather/wind":
				if c.Kind != "add" || c.Before != "" || c.After != "false" {
					t.Fatal(c)
				}
			case "weather/@version":
				continue
			default:
				t.Fatal(c)
			}
			seen++
		}
	}
	if seen != 4 || !strings.Contains(string(pl.result), "fog") {
		t.Fatalf("incomplete changes: %+v", pl.Steps)
	}
	if err := verifyInputs(t.Context(), src, pl, false); err != nil {
		t.Fatal(err)
	}
}

const oldWeather = "  weather { distance=42 strength=true obsolete=7 }\n"
