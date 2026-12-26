package scriptfields

import (
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/script/abi"
	"go.akarpov.ru/aego/script/vm"
)

const ServiceID = "script.fields"

type Ref struct {
	Node     scene.NodeHandle
	Instance vm.InstanceID
	Script   string
	Field    string
	Kind     abi.Kind
	Slot     int
	Layout   any
}

type Fields interface {
	ResolveField(node scene.NodeHandle, script, field string) (Ref, bool)
	LoadField(ref *Ref) (vm.Value, bool)
	StoreField(ref *Ref, v vm.Value) bool
}
