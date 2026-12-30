//go:build aego_export_smoke && amd64

package export

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"go.akarpov.ru/aego/app/projects"
)

type performanceBuild struct {
	phase, vm, rewind                   string
	update, scrub, off, counters, calls []float64
}

func TestPairedPerformance(t *testing.T) {
	root, err := projects.EngineRoot("")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOWORK", "off")
	for _, key := range []string{"GL", "KEYS", "PROF", "EXAMPLE", "MEMRATE"} {
		t.Setenv("AEGO_REWIND_"+key, "")
	}
	original := legacyEngine(t, root)
	t.Logf("baseline=%s host=%s", previousRelease, strings.TrimSpace(string(legacyCommand(t, root, "go", "version"))))
	for _, name := range []string{"script/runtime/bench_test.go", "tests/integration/scrub_bench_test.go", "tests/integration/testdata/platformer_run.aeinput"} {
		if !bytes.Equal(readEpisodeFile(t, original, name), readEpisodeFile(t, root, name)) {
			t.Fatalf("%s differs between builds", name)
		}
	}
	build := func(phase, src string) *performanceBuild {
		dir := t.TempDir()
		b := &performanceBuild{phase: phase, vm: filepath.Join(dir, "vm"), rewind: filepath.Join(dir, "rewind")}
		for _, pkg := range []struct{ name, bin string }{{"./script/runtime", b.vm}, {"./tests/integration", b.rewind}} {
			legacyCommand(t, src, "go", "test", "-c", "-tags", "aego_nonative", "-o", pkg.bin, pkg.name)
		}
		return b
	}
	before, after := build("baseline", original), build("candidate", root)
	// Both binaries resolve the platformer relative to the same unmodified fixture.
	t.Setenv("GOMAXPROCS", "1")
	order := []*performanceBuild{before, after}
	for pair := 1; pair <= 6; pair++ {
		for _, b := range order {
			t.Logf("pair=%d phase=%s", pair, b.phase)
			b.measureVM(t, original)
			b.measureRewind(t, original)
		}
		slices.Reverse(order)
	}
	summarizePair(t, "VM ns/frame", before.update, after.update, 3)
	summarizePair(t, "scrub p95 ns/seek", before.scrub, after.scrub, 10)
	summarizePair(t, "counters ns/frame", after.off, after.counters, 10)
	summarizePair(t, "8192-event trace ns/frame", after.off, after.calls, 0)
	runLifetime(t, root, "script/debugger", "aego_nonative", "TestBoundedSliceWatch", "stack and locals: 100000 elements")
	runLifetime(t, root, "asset/pipeline", "aego_nonative", "TestDependencyGraphScale/current/builtin/live", "10000 assets 50000 edges")
	for _, b := range order {
		t.Logf("%s/pairs checked", b.phase)
	}
}

func measuredTest(t *testing.T, dir, bin string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), bin, args...)
	cmd.Dir = dir
	start := time.Now()
	out, err := cmd.CombinedOutput()
	if err != nil || bytes.Contains(out, []byte("--- SKIP:")) || !bytes.Contains(out, []byte("\nPASS\n")) {
		t.Fatalf("%s %v: %v\n%s", bin, args, err, out)
	}
	p := cmd.ProcessState
	t.Logf("%s wall=%s user=%s system=%s peakRSS=%d KiB\n%s", filepath.Base(bin), time.Since(start), p.UserTime(), p.SystemTime(), p.SysUsage().(*syscall.Rusage).Maxrss, out)
	return string(out)
}

func (b *performanceBuild) measureVM(t *testing.T, src string) {
	t.Helper()
	out := measuredTest(t, filepath.Join(src, "script/runtime"), b.vm, "-test.run=^TestUpdateZeroAllocs2k$", "-test.bench=^Benchmark(Update2k|Profile2k)$", "-test.benchmem", "-test.benchtime=300ms", "-test.v")
	if !strings.Contains(out, "--- PASS: TestUpdateZeroAllocs2k ") {
		t.Fatal("missing steady-state allocation check")
	}
	collect := func(name string, dst *[]float64) {
		for line := range strings.SplitSeq(out, "\n") {
			f := strings.Fields(line)
			if len(f) < 4 || f[0] != name || f[3] != "ns/op" {
				continue
			}
			ns, err := strconv.ParseFloat(f[2], 64)
			if err != nil || !(ns > 0) || !strings.Contains(line, "42000 instr/frame") || !strings.HasSuffix(line, " 0 allocs/op") {
				t.Fatal("unexpected benchmark:", line)
			}
			*dst = append(*dst, ns)
			return
		}
		t.Fatal("missing benchmark", name)
	}
	collect("BenchmarkUpdate2k", &b.update)
	if b.phase == "candidate" {
		collect("BenchmarkProfile2k/off", &b.off)
		collect("BenchmarkProfile2k/counters", &b.counters)
		collect("BenchmarkProfile2k/calls", &b.calls)
	}
}

func (b *performanceBuild) measureRewind(t *testing.T, src string) {
	t.Helper()
	t.Setenv("AEGO_REWIND_MEASURE", filepath.Join(t.TempDir(), "scrub.tsv"))
	out := measuredTest(t, filepath.Join(src, "tests/integration"), b.rewind, "-test.run=^TestRewindScrubMeasure$", "-test.v")
	drag := regexp.MustCompile(`drag 30\s+n=360\s+p50=\S+\s+p95=(\S+).*replayed/seek=(\d+)`).FindStringSubmatch(out)
	if len(drag) != 3 || !strings.Contains(out, "record: 3600 frames, tick 3600,") {
		t.Fatal("missing rewind observations")
	}
	n, err := strconv.Atoi(drag[2])
	if err != nil || n <= 0 || n >= 3600 {
		t.Fatal("invalid replay count", drag[2])
	}
	d, err := time.ParseDuration(drag[1])
	if err != nil || d <= 0 {
		t.Fatal("invalid drag p95", drag[1])
	}
	b.scrub = append(b.scrub, float64(d))
}

func summarizePair(t *testing.T, name string, base, current []float64, budget float64) {
	t.Helper()
	if len(base) < 3 || len(current) != len(base) {
		t.Fatal("incomplete comparison", name)
	}
	stats := func(values []float64) (float64, float64) {
		v := slices.Sorted(slices.Values(values))
		n := len(v)
		return (v[(n-1)/2] + v[n/2]) / 2, v[(n*95-1)/100]
	}
	a, ap := stats(base)
	b, bp := stats(current)
	change := 100 * (b/a - 1)
	t.Logf("%s median %.0f → %.0f p95 %.0f → %.0f delta %+.2f%%", name, a, b, ap, bp, change)
	if budget > 0 && change > budget {
		t.Errorf("%s exceeds %.0f%% target, inspect raw pair timings", name, budget)
	}
}
