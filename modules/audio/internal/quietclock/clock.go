package quietclock

import (
	"math"
	"time"
)

// Clock retains silent fractional frames across rate changes; the owner serializes calls and queues at the same command boundary.
type Clock struct {
	at        time.Time
	rate      int64
	remainder int64 // billionths of one output frame
	started   bool
}

const maxWorkerSampleRate = 768000

func (c *Clock) Start(now time.Time, rate int) bool {
	if now.IsZero() || rate <= 0 || rate > maxWorkerSampleRate {
		return false
	}
	*c = Clock{at: now, rate: int64(rate), started: true}
	return true
}

func (c *Clock) Advance(now time.Time) (int64, bool) {
	if !c.started || now.IsZero() || now.Before(c.at) {
		return 0, false
	}
	elapsed := now.Sub(c.at)
	seconds := int64(elapsed / time.Second)
	nanos := int64(elapsed % time.Second)
	frac := nanos*c.rate + c.remainder // bounded by 1e9 * 768000
	extra := frac / int64(time.Second)
	if seconds > (math.MaxInt64-extra)/c.rate {
		return 0, false
	}
	frames := seconds*c.rate + extra
	c.at = now
	c.remainder = frac % int64(time.Second)
	return frames, true
}

// SetRate must follow Advance at the old rate at the exact transition time.
func (c *Clock) SetRate(rate int) bool {
	if !c.started || rate <= 0 || rate > maxWorkerSampleRate {
		return false
	}
	c.rate = int64(rate)
	return true
}

func (c *Clock) Started() bool { return c.started }
func (c *Clock) Stop()         { *c = Clock{} }
