package crash

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/core/trace"
	"go.akarpov.ru/aego/engine/recorder"
)

const Dir = ".aego/crash"

type Ring struct {
	mu    sync.Mutex
	lines []string
	head  int
	n     int
}

func NewRing(n int) *Ring {
	return &Ring{lines: make([]string, min(1024, max(n, 1)))}
}

func (r *Ring) Write(rec log.Record) {
	var b strings.Builder
	b.WriteString(strconv.FormatFloat(rec.Time, 'f', 3, 64) + " " + rec.Level.String() + " [" + string(rec.Channel) + "] " + limited(rec.Msg, 4096))
	for _, f := range rec.Fields {
		if b.Len() >= 4096 {
			break
		}
		b.WriteString(" " + limited(f.Key, 128) + "=" + limited(fmt.Sprint(f.Val), 4096))
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.n < len(r.lines) {
		r.lines[(r.head+r.n)%len(r.lines)] = limited(b.String(), 4096)
		r.n++
		return
	}
	r.lines[r.head] = limited(b.String(), 4096)
	r.head = (r.head + 1) % len(r.lines)
}

func (r *Ring) Lines() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.copyLines()
}

func (r *Ring) copyLines() []string {
	out := make([]string, r.n)
	for i := range out {
		out[i] = r.lines[(r.head+i)%len(r.lines)]
	}
	return out
}

type Bundle struct {
	Recording [32]byte
	Root      string
	Dir       string
	Kind      string
	Code      string
	Omitted   []string
	Where     string
	Panic     any
	Stack     []byte
	Script    string
	Trace     *trace.Tracer
	Events    *recorder.Recorder
	Names     func(ids.NodeID) string
	Scene     []byte
	Log       *Ring
	Info      [][2]string
}

func sanitizer() func(string) string {
	home, _ := os.UserHomeDir()
	return func(s string) string {
		return hideHome(s, home)
	}
}

func hideHome(s, home string) string {
	if home == "" {
		return s
	}
	// Windows paths can appear with either separator in stack traces and logs.
	for _, prefix := range [2]string{home, strings.ReplaceAll(home, `\`, "/")} {
		s = strings.ReplaceAll(s, prefix+`\`, "~/")
		s = strings.ReplaceAll(s, prefix+"/", "~/")
		s = strings.ReplaceAll(s, prefix, "~")
	}
	return s
}
