package edit

import (
	"bytes"
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"runtime/metrics"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// Race runs print test names via -v. Record resource use even if the current test stops responding.
func monitorTests(out io.Writer, interval, timeout time.Duration) func() {
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		start := time.Now()
		heartbeat := time.NewTicker(interval)
		defer heartbeat.Stop()
		var snapshot <-chan time.Time
		if timeout > 0 {
			timer := time.NewTimer(timeout - min(time.Minute, timeout/5))
			defer timer.Stop()
			snapshot = timer.C
		}
		samples := []metrics.Sample{
			{Name: "/memory/classes/heap/objects:bytes"},
			{Name: "/memory/classes/heap/stacks:bytes"},
			{Name: "/gc/cycles/total:gc-cycles"},
		}
		report := func(event string) {
			metrics.Read(samples)
			fmt.Fprintf(out, "editor race %s elapsed=%v goroutines=%d heap=%d stacks=%d gc=%d\n",
				event, time.Since(start).Round(time.Millisecond), runtime.NumGoroutine(),
				samples[0].Value.Uint64(), samples[1].Value.Uint64(), samples[2].Value.Uint64())
		}
		report("start")
		for {
			select {
			case <-stop:
				report("end")
				return
			case <-heartbeat.C:
				report("progress")
			case <-snapshot:
				report("before timeout")
				buf := make([]byte, 1<<20)
				n := runtime.Stack(buf, true)
				writeStacks(out, buf[:n])
				if n == len(buf) {
					fmt.Fprintln(out, "editor race stack limit reached")
				}
			}
		}
	}()
	return func() { close(stop); <-done }
}

// Keep wait states, functions and file names. Drop arguments and absolute paths.
func writeStacks(out io.Writer, data []byte) {
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSuffix(line, "\n")
		switch {
		case strings.HasPrefix(line, "\t"):
			file, _, _ := strings.Cut(strings.TrimSpace(line), " +0x")
			line = "\t" + filepath.Base(file)
		case strings.HasSuffix(line, ")"):
			if i := strings.LastIndexByte(line, '('); i >= 0 {
				line = line[:i]
			}
		}
		fmt.Fprintln(out, line)
	}
}

func TestRaceProgress(t *testing.T) {
	var out bytes.Buffer
	writeStacks(&out, []byte("goroutine 4 [chan receive]:\nexample.(*Reader).Read(0x1234)\n\t/private/file.go:42 +0x19\n"))
	if got := out.String(); got != "goroutine 4 [chan receive]:\nexample.(*Reader).Read\n\tfile.go:42\n" {
		t.Fatal(got)
	}
	out.Reset()
	stop := monitorTests(&out, time.Hour, 0)
	stop()
	if !strings.Contains(out.String(), "editor race start") || !strings.Contains(out.String(), "editor race end") || strings.Contains(out.String(), "before timeout") {
		t.Fatal(out.String())
	}
}

func TestRaceProgressBeforeTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var out bytes.Buffer
		stop := monitorTests(&out, 30*time.Second, 30*time.Minute)
		time.Sleep(29*time.Minute + 10*time.Second)
		stop()
		log := out.String()
		if !strings.Contains(log, "editor race progress elapsed=30s") {
			t.Fatal("expected periodic samples before the final minute")
		}
		if strings.Count(log, "before timeout") != 1 || !strings.Contains(log, "before timeout elapsed=29m0s") || !strings.Contains(log, "TestRaceProgressBeforeTimeout") {
			t.Fatal("missing pre-timeout stack trace")
		}
	})
}
