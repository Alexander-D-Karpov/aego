package agent

import (
	"go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/project/defaults"
)

type settingSchema struct {
	Kind      string   `json:"kind"`
	Owner     string   `json:"owner"`
	Version   int      `json:"ownerVersion"`
	Default   string   `json:"default"`
	Title     string   `json:"title"`
	Unit      string   `json:"unit,omitempty"`
	Min       *float64 `json:"min,omitempty"`
	Max       *float64 `json:"max,omitempty"`
	Step      float64  `json:"step,omitempty"`
	Choices   []string `json:"choices,omitempty"`
	DependsOn []string `json:"dependsOn,omitempty"`
	Former    []string `json:"former,omitempty"`
	Player    bool     `json:"player"`
	Portable  bool     `json:"portable"`
	Confirm   bool     `json:"confirm"`
	Restart   bool     `json:"restart"`
	Script    []string `json:"script,omitempty"`
	Guide     string   `json:"guide"`
}

func (s *Session) describeDefaults(a Args, l defaults.Layer, values map[string]projectValue) error {
	var other map[string]projectValue
	if a.Has("compare") {
		peer := l
		peer.ID = a.Str("compare")
		if peer.ID == "project" {
			peer.ID = ""
		}
		var err error
		other, _, err = valuesFor(peer)
		if err != nil {
			return err
		}
	}
	query := a.Str("search")
	var keys settings.ScriptKeys
	if a.Bool("schema") && s.Modules != nil {
		for _, p := range s.Modules.Provided(settings.ScriptKeysKind) {
			if k, ok := p.Value.(settings.ScriptKeys); ok {
				keys = k
				break
			}
		}
	}
	st := l.Store
	for id, value := range values {
		k := st.Key(id)
		d := st.Desc(k)
		if !d.Matches(query, "ru") && !d.Matches(query, "en") {
			delete(values, id)
			continue
		}
		if v, ok := other[id]; ok {
			value.Compare = &v
		}
		if a.Bool("schema") {
			info := &settingSchema{Kind: d.Kind.String(), Owner: d.Owner, Version: st.Version(k), Default: st.EditText(k, d.Default), Title: d.Text(), Unit: d.Unit, Step: d.Step,
				DependsOn: d.DependsOn, Former: d.Former, Player: d.Flags.Has(settings.User), Portable: d.Flags.Has(settings.Portable), Confirm: d.Flags.Has(settings.Confirm), Restart: d.Flags.Has(settings.Restart), Guide: "setting/" + id}
			if d.HasMin {
				info.Min = &d.Min
			}
			if d.HasMax {
				info.Max = &d.Max
			}
			for _, choice := range d.Choices {
				info.Choices = append(info.Choices, choice.Name)
			}
			if keys.Accepts != nil {
				for _, op := range []string{"Get", "Set", "Override"} {
					for _, kind := range []string{"Bool", "Int", "Float", "String"} {
						if keys.Accepts(op+kind, d) {
							info.Script = append(info.Script, keys.Module+"."+op+kind)
						}
					}
				}
			}
			value.Schema = info
		}
		values[id] = value
	}
	return nil
}
