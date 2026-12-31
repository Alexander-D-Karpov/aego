package main

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	p := filepath.Join(t.TempDir(), "out.txt")
	data := "goos: linux\npkg: aego/x\n" +
		"BenchmarkStep-16 \t 100 \t 1000 ns/op \t 0 B/op \t 0 allocs/op\n" +
		"BenchmarkStep-16 \t 100 \t 1100 ns/op \t 0 B/op \t 0 allocs/op\n" +
		"BenchmarkRay \t 50 \t 300 ns/op \t 2 allocs/op\n" +
		"PASS\n"
	if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := parse(p)
	if err != nil {
		t.Fatal(err)
	}
	if s := got["aego/x.BenchmarkStep"]; s == nil || len(s.ns) != 2 || s.ns[1] != 1100 || len(s.allocs) != 2 {
		t.Fatalf("step = %+v", s)
	}
	if s := got["aego/x.BenchmarkRay"]; s == nil || s.allocs[0] != 2 {
		t.Fatalf("ray = %+v", s)
	}
}

func TestGate(t *testing.T) {
	bench := func(names ...string) map[string]*series {
		out := map[string]*series{}
		for _, n := range names {
			out[n] = &series{ns: []float64{100}, allocs: []float64{0}}
		}
		return out
	}
	allocating := bench("aego/x.BenchmarkStep")
	allocating["aego/x.BenchmarkStep"].allocs[0] = 500
	for _, c := range []struct {
		name       string
		base, head map[string]*series
		timing, ok bool
	}{
		{"same", bench("aego/x.BenchmarkStep"), bench("aego/x.BenchmarkStep"), false, true},
		{"more allocations", bench("aego/x.BenchmarkStep"), allocating, false, false},
		{"new benchmark", bench("aego/x.BenchmarkStep"), bench("aego/x.BenchmarkStep", "aego/x.BenchmarkRay"), false, true},
		{"missing from the allocation gate", bench("aego/x.BenchmarkStep", "aego/x.BenchmarkRay"), bench("aego/x.BenchmarkStep"), false, false},
		{"missing from a timing comparison", bench("aego/x.BenchmarkStep", "aego/x.BenchmarkRay"), bench("aego/x.BenchmarkStep"), true, true},
		{"renamed package", bench("aego/x.BenchmarkStep"), bench("example.org/aego/x.BenchmarkStep"), true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := gate(io.Discard, c.base, c.head, limits{alpha: 0.05, tolerance: 10, timing: c.timing}); got != c.ok {
				t.Fatalf("gate = %v, want %v", got, c.ok)
			}
		})
	}
}

// The gate matches benchmarks by package path, so the committed baselines must name packages that exist.
func TestBaselinePackagesExist(t *testing.T) {
	root := filepath.Join("..", "..")
	files, err := filepath.Glob(filepath.Join(root, "tools", "bench", "baseline", "*.txt"))
	if err != nil || len(files) == 0 {
		t.Fatalf("baselines = %v, %v", files, err)
	}
	for _, name := range files {
		f, err := os.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			pkg, ok := strings.CutPrefix(sc.Text(), "pkg: ")
			if !ok {
				continue
			}
			dir, ok := strings.CutPrefix(pkg, "go.akarpov.ru/aego/")
			if info, err := os.Stat(filepath.Join(root, dir)); !ok || err != nil || !info.IsDir() {
				t.Errorf("%s: package %s does not exist", filepath.Base(name), pkg)
			}
		}
		if err := sc.Err(); err != nil {
			t.Fatal(err)
		}
	}
}
