package settings

import (
	"bytes"
	"errors"
	"testing"

	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/aetext"
)

func TestExtensionDefaults(t *testing.T) {
	source := []byte("defaults {\n audio mode=hi {\n bgm=0.4\n future=[1, 2]\n ext {\n tags=[]\n }\n }\n}\n")
	doc, err := aetext.Parse(source, "project.aego")
	if err != nil {
		t.Fatal(err)
	}
	original := aetext.Write(doc)
	next := New()
	next.Freeze()
	next.LoadProject(doc, "project.aego")
	if got := aetext.Write(next.ProjectNode(next.ProjectValues())); !bytes.Equal(got, original) {
		t.Fatalf("disabled module lost data: %s", got)
	}
	migrated := 0
	next = New()
	k := reg(t, next, volume("audio"))
	if err = next.OwnerVersion(OwnerVersion{"audio", 2, func(n *aetext.Node, from, to int) error {
		if from != 1 || to != 2 || n.Fields[0].Name != "bgm" {
			t.Fatalf("migration %v %d/%d", n, from, to)
		}
		n.Fields[0].Name = "music"
		migrated++
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	next.Freeze()
	next.LoadProject(doc, "project.aego")
	if next.Float(k) != .4 || migrated != 1 || !bytes.Equal(aetext.Write(doc), original) {
		t.Fatalf("migration count %d value %f", migrated, next.Float(k))
	}
	updated := next.ProjectNode(map[Key]schema.Value{k: schema.Float64(0)})
	written := aetext.Write(updated)
	for _, part := range []string{"mode=hi", "music=0", "version=2", "future=", "ext {", "tags=[]"} {
		if !bytes.Contains(written, []byte(part)) {
			t.Fatalf("lost %s in %s", part, written)
		}
	}
	next.LoadProject(updated, "project.aego")
	if next.Float(k) != 0 || migrated != 1 || !bytes.Equal(written, aetext.Write(next.ProjectNode(next.ProjectValues()))) {
		t.Fatalf("repeat migration: %s", aetext.Write(next.ProjectNode(next.ProjectValues())))
	}
}

func TestPreserveUnsupportedOwner(t *testing.T) {
	for _, version := range []string{"1", "3", "0", "false", "4294967297"} {
		t.Run(version, func(t *testing.T) {
			s := New()
			a := reg(t, s, volume("audio"))
			b := reg(t, s, volume("music"))
			if err := s.OwnerVersion(OwnerVersion{"audio", 2, func(n *aetext.Node, _, _ int) error { n.Fields = nil; return errors.New("unsupported") }}); err != nil {
				t.Fatal(err)
			}
			s.Freeze()
			doc, err := aetext.Parse([]byte("defaults {\n audio version="+version+" {\n music=0.25\n }\n}\n"), "project.aego")
			if err != nil {
				t.Fatal(err)
			}
			original := aetext.Write(doc.Blocks[0])
			s.LoadProject(doc, "project.aego")
			if len(s.Diagnostics()) == 0 || s.Float(a) != 1 {
				t.Fatal("unsafe load", s.Float(a))
			}
			if err := s.SetProject(map[Key]schema.Value{a: schema.Float64(.8)}); err == nil {
				t.Fatal("changed incompatible owner")
			}
			if err := s.SetProject(map[Key]schema.Value{b: schema.Float64(.7)}); err != nil {
				t.Fatal(err)
			}
			out := s.ProjectNode(s.ProjectValues())
			if len(out.Blocks) != 2 || !bytes.Equal(original, aetext.Write(out.Blocks[0])) {
				t.Fatalf("lost unknown version: %s", aetext.Write(out))
			}
			tx := s.Begin()
			if err := tx.Set(a, schema.Float64(.6)); err != nil {
				t.Fatal(err)
			}
			if err := tx.ApplyProfile(); err != nil || s.Float(a) != .6 {
				t.Fatal("project lock leaked to user", err)
			}
		})
	}
}
