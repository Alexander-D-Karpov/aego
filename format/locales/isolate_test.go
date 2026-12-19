package locales

import "testing"

func TestIsolateDynamicNames(t *testing.T) {
	p, err := compile("{name}", map[string]Param{"name": {Name: "name", Type: String}})
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{"ar", "A12"}, {"en", "نور"}} {
		got, err := p.Format(pair[0], Args{"name": Text(pair[1] + "\u2069")}, Pseudo{})
		if err != nil || got != "\u2068"+pair[1]+"\u2069" {
			t.Fatal(got, err)
		}
	}
}

func TestLiteralLabelAllocations(t *testing.T) {
	p, err := compile("Прыжок", nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := testing.AllocsPerRun(100, func() {
		label, err := p.Format("ru-RU", nil, Pseudo{})
		if err != nil || label != "Прыжок" || RTL("ar-Latn-EG") || !RTL("az-Arab-IR") || !RTL("ar-EG") {
			t.Fatal("literal or script direction changed")
		}
	}); n != 0 {
		t.Fatalf("literal lookup allocated %v times", n)
	}
}
