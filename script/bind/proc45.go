package bind

import (
	"go.akarpov.ru/aego/script/abi"
	"go.akarpov.ru/aego/script/vm"
)

func Proc4[A, B, C, D any](m *Module, name string, f func(*Ctx, A, B, C, D), opts ...Option) {
	ca, ea := codecOf[A](m.reg)
	cb, eb := codecOf[B](m.reg)
	cc, ec := codecOf[C](m.reg)
	cd, ed := codecOf[D](m.reg)
	if !m.valid(name, ea, eb, ec, ed) {
		return
	}
	ob := ca.slots
	oc := ob + cb.slots
	od := oc + cc.slots
	m.add(name, []abi.TypeRef{ca.ref, cb.ref, cc.ref, cd.ref}, abi.T(abi.Void), func(mc *vm.Machine, w []vm.Value) error {
		x, err := ctxOf(mc)
		if err != nil {
			return err
		}
		f(x, ca.get(mc, w), cb.get(mc, w[ob:]), cc.get(mc, w[oc:]), cd.get(mc, w[od:]))
		return x.finish()
	}, opts)
}

func Proc5[A, B, C, D, E any](m *Module, name string, f func(*Ctx, A, B, C, D, E), opts ...Option) {
	ca, ea := codecOf[A](m.reg)
	cb, eb := codecOf[B](m.reg)
	cc, ec := codecOf[C](m.reg)
	cd, ed := codecOf[D](m.reg)
	ce, ee := codecOf[E](m.reg)
	if !m.valid(name, ea, eb, ec, ed, ee) {
		return
	}
	ob := ca.slots
	oc := ob + cb.slots
	od := oc + cc.slots
	oe := od + cd.slots
	m.add(name, []abi.TypeRef{ca.ref, cb.ref, cc.ref, cd.ref, ce.ref}, abi.T(abi.Void), func(mc *vm.Machine, w []vm.Value) error {
		x, err := ctxOf(mc)
		if err != nil {
			return err
		}
		f(x, ca.get(mc, w), cb.get(mc, w[ob:]), cc.get(mc, w[oc:]), cd.get(mc, w[od:]), ce.get(mc, w[oe:]))
		return x.finish()
	}, opts)
}
