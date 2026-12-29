package export

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/project"
)

func (j *job) projectDefaults(man *module.Manifest, sections *module.Sections) error {
	p := j.p
	if err := p.CheckOverrides(); err != nil {
		return err
	}
	if p.Settings == nil && len(p.Overrides) == 0 {
		return nil
	}
	s, err := man.NewSettings()
	if err != nil {
		return err
	}
	s.SetNames(sections.Names)
	s.Freeze()
	s.LoadProject(p.Settings, project.FileName)
	if ds := s.Diagnostics(); len(ds) > 0 {
		return fmt.Errorf("project defaults: %s", ds[0].Message)
	}
	target := "desktop"
	if j.t.Web() {
		target = "web"
	}
	r, err := s.Resolve(s.ProjectValues(), p.OverrideBlock(target), p.OverrideBlock(j.opt.PresetID))
	if err != nil {
		return err
	}
	if len(r.Unavailable) != 0 {
		return fmt.Errorf("project defaults for %s require a compatible settings provider for %s", target, r.Unavailable[0])
	}
	j.defaults = s.ProjectNode(r.Values)
	if j.rep != nil {
		if j.defaults != nil {
			digest := sha256.Sum256(aetext.Write(j.defaults))
			j.rep.DefaultsHash = hex.EncodeToString(digest[:])
		}
		j.rep.DefaultSources = make(map[string]string, len(r.Origins))
		for k, src := range r.Origins {
			j.rep.DefaultSources[s.Desc(k).ID] = src
		}
	}
	return nil
}
