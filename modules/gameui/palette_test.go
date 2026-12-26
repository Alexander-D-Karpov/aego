package gameui

import (
	"testing"

	"go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/uidoc"
)

func TestPaletteStates(t *testing.T) {
	base, err := uidoc.Parse([]byte(controlSource()), "empty.aeui")
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range uidoc.Palette() {
		// Includes expand to the linked widgets, covered by TestStagedReloadAndIndependentRoots.
		if kind.Name == "include" {
			continue
		}
		for _, mode := range []string{"default", "edited", "disabled"} {
			t.Run(kind.Name+"/"+mode, func(t *testing.T) {
				edited := mode == "edited"
				off := mode == "disabled"
				r := mathx.Rect{X: 40, Y: 30, W: 240, H: 72}
				if edited {
					r.W = 200
				}
				doc, id, err := base.Insert(base.Root, 0, kind.Name, r, func(n *aetext.Node) {
					if off {
						n.SetField("enabled", aetext.Bool(false))
					}
					if !edited {
						return
					}
					switch kind.Name {
					case "dialog", "notice", "popup":
						n.SetField("open", aetext.Bool(true))
					case "slider", "stepper", "progress":
						n.SetField("value", aetext.Float32(1))
					case "label", "hint", "textInput", "button":
						n.SetField("text", aetext.String("Пример"))
					case "checkbox", "toggle", "radio":
						n.SetField("checked", aetext.Bool(true))
					case "list", "dropdown", "tabs":
						n.SetField("key", aetext.String("B"))
					}
				})
				if err != nil {
					t.Fatal(err)
				}
				h, k, s := controls(t, string(doc.Text()))
				h.paint(k, s)
				before := h.element(k, s, 1)
				if before.Element != id || before.Role != kind.Name || before.Enabled == off || (h.state(k, s, 1)&uidoc.Disabled != 0) != off {
					t.Fatalf("unexpected state %+v", before)
				}
				can := kind.Focusable && !off
				if before.Interactive != can || h.RequestFocus(s.reference(1), 0) != can {
					t.Fatalf("focus expected %v, got %+v", can, before)
				}
				switch kind.Name {
				case "dialog", "notice", "popup":
					if before.Open != edited {
						t.Fatal("open", before.Open)
					}
				case "label", "hint", "textInput", "button":
					if edited && before.Text != "Пример" {
						t.Fatal("text", before.Text)
					}
				case "checkbox", "toggle", "radio":
					if before.Checked != edited {
						t.Fatal("checked", before.Checked)
					}
				case "list", "dropdown", "tabs":
					if (before.Selection == "B") != edited {
						t.Fatal("selection", before.Selection)
					}
				case "slider", "stepper", "progress":
					if edited && before.Value != 1 {
						t.Fatal("value", before.Value)
					}
				}
				h.sendTest(inputactions.Submit)
				h.sendTest(inputactions.End)
				after := h.element(k, s, 1)
				if !can {
					if before.Checked != after.Checked || before.Value != after.Value || before.Selection != after.Selection || before.Editing != after.Editing || before.Open != after.Open {
						t.Fatalf("input changed non-interactive control %+v", after)
					}
					return
				}
				switch kind.Name {
				case "checkbox", "toggle":
					if after.Checked == before.Checked {
						t.Fatal("did not toggle")
					}
				case "radio":
					if !after.Checked {
						t.Fatal("not selected")
					}
				case "textInput":
					if !after.Editing {
						t.Fatal("not editing")
					}
				case "dropdown":
					if !after.Open {
						t.Fatal("not open")
					}
				case "slider", "stepper":
					if after.Value != s.numeric(1).Max {
						t.Fatal("end", after.Value)
					}
				}
			})
		}
	}
}
