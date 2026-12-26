package commands

import "go.akarpov.ru/aego/engine/schema"

type FieldValue struct {
	Field schema.FieldID
	Value schema.Value
}
