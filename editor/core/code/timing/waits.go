package timing

import (
	"fmt"
	"strconv"
	"time"

	"go.akarpov.ru/aego/core/trace"
	"go.akarpov.ru/aego/engine/i18n"
)

// Waits adds only observed intervals from this capture.
type Waits struct {
	Resumes, Missing     int
	Suspended, DebugWait time.Duration
}

func (w *Waits) Add(c trace.Call) {
	if c.Resumed {
		w.Resumes++
		if !c.MatchedYield {
			w.Missing++
		}
	}
	w.Suspended += c.Suspended
	w.DebugWait += c.DebugWait
}

func (w Waits) Tooltip() string {
	if w.Resumes == 0 && w.DebugWait == 0 {
		return ""
	}
	slept := fmt.Sprintf("%.3f", w.Suspended.Seconds()*1000)
	if w.Missing > 0 {
		slept = "—"
	}
	return "\n" + i18n.Tr("editor.profiler.waits", "Resumes {n} · suspended {sleep} ms · debugger {stop} ms", i18n.Str("n", strconv.Itoa(w.Resumes)), i18n.Str("sleep", slept), i18n.Str("stop", fmt.Sprintf("%.3f", w.DebugWait.Seconds()*1000)))
}
