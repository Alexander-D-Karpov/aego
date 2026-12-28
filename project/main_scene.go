package project

import (
	"errors"

	"go.akarpov.ru/aego/core/ids"
)

func ChangeMainScene(p *Project, before, after ids.AssetID) error {
	if p.MainScene != before {
		return errors.New("the main scene changed; refresh the project settings")
	}
	next := *p
	next.MainScene = after
	return p.Commit(&next, p.Revision())
}
