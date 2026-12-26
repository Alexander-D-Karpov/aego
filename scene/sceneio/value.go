package sceneio

import (
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/aetext"
)

func ReadValue(reg *schema.Registry, fd *schema.FieldDescriptor, v aetext.Value) (schema.Value, error) {
	l := &loader{reg: reg, report: &Report{}, name: "value"}
	return l.convert(fd, v)
}

func WriteValue(reg *schema.Registry, fd *schema.FieldDescriptor, v schema.Value) aetext.Value {
	w := &writer{reg: reg}
	return w.value(fd, v)
}
