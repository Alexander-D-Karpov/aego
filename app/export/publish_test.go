package export

import (
	"context"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/runtime/bundle"
)

func publication(t *testing.T) (*project.Project, func() (*job, *destination), string) {
	t.Helper()
	p, err := project.Create(t.TempDir(), "Test game", false)
	if err != nil {
		t.Fatal(err)
	}
	parent := t.TempDir()
	out := filepath.Join(parent, "build")
	stage := func() (*job, *destination) {
		t.Helper()
		j := &job{p: p, t: webTarget, profile: bundle.Release, out: out, l: layoutFor(webTarget, out, p), rep: &Report{Out: out}}
		d, err := j.stage()
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(j.l.binary(), []byte("candidate"), 0644); err != nil {
			t.Fatal(err)
		}
		sum, err := buildSeal(j.ctx(), j.out, true)
		if err != nil {
			t.Fatal(err)
		}
		x := &bundle.Export{Payload: hex.EncodeToString(sum[:]), Game: p.Name, Module: p.Module, Profile: j.profile, Target: j.t.String(), Binary: j.rel(j.l.binary())}
		if err = os.WriteFile(filepath.Join(j.out, bundle.ExportFile), bundle.EncodeExport(x), 0644); err != nil {
			t.Fatal(err)
		}
		return j, d
	}
	return p, stage, out
}

func TestExportPublication(t *testing.T) {
	p, stage, out := publication(t)
	first, d := stage()
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatal("published before completion")
	}
	if err := d.publish(first); err != nil {
		t.Fatal(err)
	}
	j, d := stage()
	ctx, cancel := context.WithCancel(context.Background())
	j.opt.Context = ctx
	cancel()
	if err := d.publish(j); !errors.Is(err, context.Canceled) {
		t.Fatal("published cancelled job", err)
	}
	next, d := stage()
	if err := d.publish(next); err != nil {
		t.Fatal(err)
	}
	pending, d := stage()
	local := filepath.Join(out, "local.txt")
	if err := os.WriteFile(local, []byte("user"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := d.publish(pending); err == nil {
		t.Fatal("overwrote concurrent edit")
	}
	test := &job{p: p, t: webTarget, profile: bundle.Release, out: out, l: layoutFor(webTarget, out, p)}
	if _, err := test.stage(); err == nil {
		t.Fatal("accepted a modified previous build")
	}
	if b, err := os.ReadFile(local); err != nil || string(b) != "user" {
		t.Fatal("lost local edit", err)
	}
}

func TestExportRejectsWrongOwnerAndSourceSymlink(t *testing.T) {
	p, _, out := publication(t)
	if err := os.Mkdir(out, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, bundle.ExportFile), []byte("not a manifest"), 0644); err != nil {
		t.Fatal(err)
	}
	test := &job{p: p, t: webTarget, profile: bundle.Release, out: out, l: layoutFor(webTarget, out, p)}
	if _, err := test.stage(); err == nil {
		t.Fatal("foreign folder accepted")
	}
	link := filepath.Join(t.TempDir(), "sources")
	if err := os.Symlink(p.AssetsDir(), link); err != nil {
		t.Skip(err)
	}
	test.out = filepath.Join(link, "export")
	if _, err := test.stage(); err == nil {
		t.Fatal("accepted output inside project sources")
	}
}

func TestExportDiscardsOnlyOwnCandidate(t *testing.T) {
	_, stage, out := publication(t)
	j, d := stage()
	if err := os.Rename(j.out, j.out+".moved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(j.out, 0700); err != nil {
		t.Fatal(err)
	}
	if err := d.publish(j); err == nil {
		t.Fatal("published replaced candidate")
	}
	d.discard(j)
	if _, err := os.Stat(j.out); err != nil {
		t.Fatal("deleted replacement", err)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatal("unexpected output", err)
	}
}

func TestInspectDestinationIsReadOnly(t *testing.T) {
	p, _, out := publication(t)
	inspect := func(path string) error {
		j := &job{p: p, t: webTarget, profile: bundle.Release, out: path, l: layoutFor(webTarget, path, p)}
		_, err := j.inspectDestination()
		return err
	}
	if err := inspect(filepath.Join(out, "nested")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatal("created output during Check")
	}
	if err := os.Mkdir(out, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "mine"), []byte("user"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{out, p.Root, p.ScenesDir(), filepath.Dir(p.Root), filepath.Join(p.AssetsDir(), "web")} {
		if inspect(bad) == nil {
			t.Fatal("accepted", bad)
		}
	}
}
