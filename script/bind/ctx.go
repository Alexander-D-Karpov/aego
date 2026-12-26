package bind

import (
	"errors"
	"fmt"

	"go.akarpov.ru/aego/core/clock"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/core/rng"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/script/vm"
)

var errNoCtx = errors.New("host function called without a binding context")

type Ctx struct {
	World   *engine.World
	Scene   *scene.Scene
	Input   *input.State
	Random  *rng.Source
	Log     *log.ChannelLogger
	Time    *clock.Time
	Node    scene.NodeHandle
	Recv    scene.NodeHandle
	Self    vm.InstanceID
	Dt      float32
	Fixed   float32
	Elapsed float64
	Frame   uint64
	err     error
}

func (c *Ctx) Fail(msg string) {
	if c.err == nil {
		c.err = errors.New(msg)
	}
}

func (c *Ctx) Failf(format string, args ...any) {
	if c.err == nil {
		c.err = fmt.Errorf(format, args...)
	}
}

func (c *Ctx) FailErr(err error) {
	if c.err == nil && err != nil {
		c.err = err
	}
}

func (c *Ctx) Failed() bool {
	return c.err != nil
}

func (c *Ctx) finish() error {
	err := c.err
	c.err = nil
	return err
}

func ctxOf(m *vm.Machine) (*Ctx, error) {
	c, ok := m.Env.(*Ctx)
	if !ok || c == nil {
		return nil, errNoCtx
	}
	return c, nil
}
