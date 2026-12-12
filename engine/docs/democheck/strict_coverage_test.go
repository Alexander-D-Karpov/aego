package democheck

import (
	"strings"
	"testing"
)

func TestContractRequiresEverySchemaField(t *testing.T) {
	component, contract := fixture()
	component.Fields = append(component.Fields, "test.Counter.Extra")
	err := validate(component, contract)
	if err == nil || !strings.Contains(err.Error(), "test.Counter.Extra") {
		t.Fatalf("missing schema field was accepted: %v", err)
	}
}

func TestContractRequiresRuntimeObservationAndAuthoringEdit(t *testing.T) {
	c, d := fixture()
	const runtimeField = "test.Counter.Total"
	c.Fields = append(c.Fields, runtimeField)
	c.RuntimeFields = []string{runtimeField}
	d.CoveredFields = []string{runtimeField}
	d.Actions[0].Expected = append(d.Actions[0].Expected, Expectation{Observable: runtimeField, Equals: []byte("2"), Changes: true})
	if err := validate(c, d); err != nil {
		t.Fatal(err)
	}
	d.EditableFields = append(d.EditableFields, runtimeField)
	if err := validate(c, d); err == nil {
		t.Fatal("runtime field accepted as an authoring edit")
	}
	d.EditableFields = d.EditableFields[:1]
	d.Actions[0].Expected[1].Changes = false
	if err := validate(c, d); err == nil {
		t.Fatal("unchanged readback accepted as runtime coverage")
	}
	d.Actions[0].Expected[1].Changes = true
	c.RuntimeFields = nil
	if err := validate(c, d); err == nil {
		t.Fatal("authoring field counted without an edit action")
	}
}

func TestComponentAPICoverage(t *testing.T) {
	c, d := fixture()
	c.Methods = []string{c.ID + ".Apply"}
	c.Signals = []string{c.ID + ".Changed"}
	for _, member := range []string{"Method.Count:Apply", "Signal.Count:Changed"} {
		if err := validate(c, d); err == nil || !strings.Contains(err.Error(), member) {
			t.Fatalf("missing %s: %v", member, err)
		}
		d.Actions[0].Expected = append(d.Actions[0].Expected, Expectation{
			Observable: c.ID + "." + member, Equals: []byte("1"), Changes: true,
		})
	}
	if err := validate(c, d); err != nil {
		t.Fatal(err)
	}
	d.Actions[0].Visual = nil
	d.Actions[0].Expected = d.Actions[0].Expected[1:]
	if err := validate(c, d); err == nil {
		t.Fatal("accepted call counters without a functional outcome")
	}
}

func TestNestedSchemaMemberRequiresPopulatedListEdit(t *testing.T) {
	c, d := fixture()
	f := d.Actions[0].Field
	c.Members = map[string][]string{f: {"[].shape.points[].radius"}}
	for _, raw := range []string{`[]`, `[{"shape":{"points":[]}}]`, `[{"shape":{"points":[{"size":1}]}}]`} {
		d.Actions[0].Value = []byte(raw)
		if err := validate(c, d); err == nil || !strings.Contains(err.Error(), "points[].radius") {
			t.Fatalf("accepted incomplete edit %s: %v", raw, err)
		}
	}
	d.Actions[0].Value = []byte(`[{"shape":{"points":[{"radius":1}]}}]`)
	if err := validate(c, d); err != nil {
		t.Fatal(err)
	}
}
