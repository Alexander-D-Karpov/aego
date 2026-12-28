package vm

import "go.akarpov.ru/aego/core/trace"

func (m *Machine) profileCall(fr *frame, pc int, host string) {
	f := fr.f
	c := trace.Call{Name: f.Name, File: f.File, Owner: uint64(fr.owner), Line: f.src.Line(pc)}
	c.SourceHash = f.src.Symbols.SourceHash()
	if p, ok := f.src.Symbols.At(pc); ok {
		c.Line, c.Column = p.Line, p.Column
	}
	if fr.co != 0 {
		c.Resumed = pc > 0 && host == ""
		c.Coroutine = uint64(m.cos[fr.co-1].gen)<<32 | uint64(fr.co-1)
	}
	if host != "" {
		c.Host = true
		c.Name = host
	}
	m.Profile.Begin(c, m.left)
}

func (m *Machine) closeProfile(p *trace.Calls, depth int) {
	for p.Depth() > depth {
		p.End(m.left, true)
	}
}

func (m *Machine) profiledRun(floor int) {
	defer m.closeProfile(m.Profile, m.Profile.Depth())
	m.profileCall(&m.frames[floor], m.frames[floor].pc, "")
	m.run(floor)
}
