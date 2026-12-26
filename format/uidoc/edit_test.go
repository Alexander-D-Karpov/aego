package uidoc

import (
	"bytes"
	"strings"
	"testing"

	"go.akarpov.ru/aego/format/aetext"
)

func TestBranchIdentity(t *testing.T) {
	d := mustParse(t, sample)
	before := d.Text()
	a, b := d.Elements[1].ID, d.Elements[2].ID
	renamed, err := d.Change(a, func(n *aetext.Node) { n.Label = "Changed" })
	if err != nil {
		t.Fatal(err)
	}
	moved, err := renamed.Move(a, d.Root, 1)
	if err != nil || moved.Elements[0].Children[1] != a || moved.Elements[1].Name != "Changed" {
		t.Fatal(err)
	}
	copy, m, err := moved.CopyTo(d.Root, moved, d.Root, 1)
	if err != nil {
		t.Fatal(err)
	}
	x, ok := copy.Lookup(m[a])
	if !ok || x.FocusNext != m[b] || x.FocusNext == b || strings.Count(string(copy.Text()), "persist") != 2 {
		t.Fatal("invalid remap")
	}
	single, _, err := copy.CopyTo(a, copy, copy.Root, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := single.Delete(b); err == nil || strings.Count(err.Error(), ".focusNext") != 2 {
		t.Fatalf("missing incoming references: %v", err)
	}
	if _, _, err := d.CopyTo(a, single, single.Root, 0); err == nil {
		t.Fatal("dangling cross-document reference")
	}
	if _, err := copy.Move(m[d.Root], m[d.Root], 0); err == nil {
		t.Fatal("cycle")
	}
	deleted, err := copy.Delete(m[d.Root])
	if err != nil || !bytes.Equal(moved.Text(), deleted.Text()) || !bytes.Equal(before, d.Text()) {
		t.Fatal("original changed", err)
	}
}
