package scenes

import "go.akarpov.ru/aego/core/errs"

func errInvalid(name string) error {
	return errs.New(errs.EditorCommand, "\""+name+"\" is not a valid scene name")
}
