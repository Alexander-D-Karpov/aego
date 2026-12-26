package uidoc

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/aetext"
)

type files map[ids.AssetID][]byte

func (f files) UIDocument(id ids.AssetID) ([]byte, bool) { b, ok := f[id]; return b, ok }

const sample = `ui version=1 {
root=node("00000000000000000000000000000001")
size=[1280,720]
panel "HUD" version=1 id=node("00000000000000000000000000000001") {
 children=[node("00000000000000000000000000000002"),node("ffffffffffffffffffffffffffffffff")]
}
button "Go" version=1 id=node("00000000000000000000000000000002") {
 rect=[0,10,300,80]
 text="Confirm"
 action="accept"
 focusNext=node("ffffffffffffffffffffffffffffffff")
 extension="persist"
}
button "Go" version=1 id=node("ffffffffffffffffffffffffffffffff") {
 rect=[0,100,300,80]
 text="Нет"
 action="cancel"
}
}`

func mustParse(t *testing.T, src string) *Document {
	t.Helper()
	d, err := Parse([]byte(src), "hud.aeui")
	if err != nil {
		t.Fatal(err)
	}
	return d
}
func TestRoundTrip(t *testing.T) {
	d := mustParse(t, sample)
	next := mustParse(t, string(d.Text()))
	for i := 0; i < 3; i++ {
		reloaded, err := Decode(next.Binary(), "hud")
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(reloaded.Text(), d.Text()) || !bytes.Equal(reloaded.Binary(), next.Binary()) {
			t.Fatal("unstable document")
		}
		if reloaded.Elements[2].ID.String() != strings.Repeat("f", 32) || reloaded.Elements[1].FocusNext != reloaded.Elements[2].ID {
			t.Fatal("lost full-width ID")
		}
		copy := reloaded.Source()
		copy.Blocks[1].SetField("extension", aetext.String("changed"))
		if !bytes.Contains(reloaded.Text(), []byte("persist")) {
			t.Fatal("mutated source")
		}
		next = reloaded
	}
	damaged := d.Binary()
	damaged[9] ^= 1
	if _, err := Decode(damaged, "bad"); err == nil {
		t.Fatal("accepted bad checksum")
	}
}
func TestScriptEvent(t *testing.T) {
	const action = `action="accept"`
	for _, event := range []string{ScriptCommand, ScriptAction} {
		src := strings.Replace(sample, action, action+" scriptEvent="+event, 1)
		next, err := Decode(mustParse(t, src).Binary(), "screen")
		if err != nil {
			t.Fatal(err)
		}
		if next.Elements[1].Control.ScriptEvent != event || next.Elements[2].Control.ScriptEvent != "" {
			t.Fatal("wrong event after import")
		}
	}
	for _, src := range []string{
		strings.Replace(sample, action, action+" scriptEvent=OnTypo", 1),
		strings.Replace(sample, action, action+` scriptEvent="OnUICommand"`, 1),
		strings.Replace(sample, "children=", "scriptEvent=OnUIAction children=", 1),
	} {
		if _, err := Parse([]byte(src), "bad.aeui"); err == nil || !strings.Contains(err.Error(), "scriptEvent") {
			t.Fatalf("missing field diagnostic: %v", err)
		}
	}
}

func TestInvalidDocuments(t *testing.T) {
	for _, p := range [][2]string{
		{"version=1", "version=2"}, {"button", "unknown"}, {"1280", "-1"}, {"300", "true"}, {"300", "1e100"},
		{"FFFFFFFF", "00000002"}, {"text=", "enabled=true enabled=false text="}, {"children=", "children=17 other="},
		{"root=node(\"00000000000000000000000000000001", "root=node(\"00000000000000000000000000000003"},
		{"button \"Go\"", "panel \"Go\""}, {"extension=", "nested=" + strings.Repeat("[", 10000)},
	} {
		src := strings.Replace(sample, p[0], p[1], 1)
		if p[0] == "FFFFFFFF" {
			src = strings.ReplaceAll(sample, strings.Repeat("f", 32), fmt.Sprintf("%032x", 2))
		}
		if p[0] == "button \"Go\"" {
			src = strings.Replace(src, "extension=", `children=[node("ffffffffffffffffffffffffffffffff")] extension=`, 1)
		}
		if _, err := Parse([]byte(src), "bad"); err == nil {
			t.Errorf("accepted %s", p[0])
		}
	}
	if _, err := Parse(make([]byte, MaxSource+1), "bad"); err == nil {
		t.Fatal("over budget")
	}
}

func include(t *testing.T, target ids.AssetID) []byte {
	return mustParse(t, fmt.Sprintf(`ui version=1 {
        root=node("%032x") size=[100,100]
        panel version=1 id=node("%032x") { children=[node("%032x"),node("%032x")] }
        include version=1 id=node("%032x") { document=asset("%s") }
        include version=1 id=node("%032x") { document=asset("%s") }
    }`, 1, 1, 2, 3, 2, target, 3, target)).Binary()
}
func TestBoundedExpansion(t *testing.T) {
	id := func(i int) ids.AssetID { return ids.AssetID{Lo: uint64(i)} }
	f := files{id(1): include(t, id(2))}
	if _, err := Expand(id(1), f); err == nil {
		t.Fatal("dangling reference")
	}
	f[id(2)] = include(t, id(1))
	if _, err := Expand(id(1), f); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatal(err)
	}
	f[id(2)] = mustParse(t, sample).Binary()
	tpl, err := Expand(id(1), f)
	if err != nil || len(tpl.Items) != 9 {
		t.Fatal(err)
	}
	seen := map[ElementID]bool{}
	for i, p := range tpl.Items {
		if seen[p.Key] || p.Parent >= i {
			t.Fatal("identity or order", p)
		}
		seen[p.Key] = true
	}
	for i := 2; i < 32; i++ {
		f[id(i)] = include(t, id(i+1))
	}
	f[id(32)] = mustParse(t, sample).Binary()
	if _, err := Expand(id(1), f); err == nil || !strings.Contains(err.Error(), "expanded UI") {
		t.Fatal(err)
	}
}

func TestDocumentBoundaries(t *testing.T) {
	tree := func(count int, chain bool) string {
		var b strings.Builder
		fmt.Fprintf(&b, `ui version=1 {root=node("%032x") size=[1,1]`, 1)
		for i := 1; i <= count; i++ {
			fmt.Fprintf(&b, `panel version=1 id=node("%032x") {`, i)
			if i < count && (i == 1 || chain) {
				b.WriteString("children=[")
				for j := i + 1; j <= count; j++ {
					if j != i+1 {
						b.WriteByte(',')
					}
					fmt.Fprintf(&b, `node("%032x")`, j)
					if chain {
						break
					}
				}
				b.WriteByte(']')
			}
			b.WriteByte('}')
		}
		b.WriteByte('}')
		return b.String()
	}
	for _, chain := range []bool{false, true} {
		limit := MaxElements
		if chain {
			limit = MaxDepth
		}
		mustParse(t, tree(limit, chain))
		if _, err := Parse([]byte(tree(limit+1, chain)), "over"); err == nil {
			t.Fatal("accepted", limit+1)
		}
	}
}
