package editor

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/ui/widgets"
)

func record(v aetext.Value) *aetext.Node { return &aetext.Node{Fields: v.Obj} }

func lookupRecord(list aetext.Value, key, id string) int {
	return slices.IndexFunc(list.List, func(v aetext.Value) bool { return stringValue(record(v), key) == id })
}

func mergeRoles(doc *aetext.Node, roles []aetext.Value) error {
	if len(roles) == 0 {
		return nil
	}
	cast, _ := doc.Field("speakers")
	for _, role := range roles {
		id := stringValue(record(role), "id")
		if j := lookupRecord(cast, "id", id); j >= 0 {
			if aetext.FormatValue(cast.List[j]) != aetext.FormatValue(role) {
				return fmt.Errorf("speaker %q has different settings in the destination", id)
			}
			continue
		}
		cast.List = append(cast.List, role.Clone())
	}
	doc.SetField("speakers", aetext.List(cast.List...))
	return nil
}

func (v *graphView) assign(id, role, emotion string) error {
	return v.edit(id, func(n *aetext.Node) {
		if role != stringValue(n, "speaker") {
			n.RemoveField("expressions")
		}
		n.RemoveField("speaker")
		n.RemoveField("emotion")
		if role != "" {
			n.SetField("speaker", aetext.String(role))
			if emotion != "" && emotion != "neutral" {
				n.SetField("emotion", aetext.String(emotion))
			}
		}
	})
}

func (v *graphView) roleDialog(line, existing string) {
	rev := v.rev
	positions := []string{"left", "center", "right"}
	facing := []string{i18n.Tr("editor.dialogue.original", "Original"), i18n.Tr("editor.dialogue.flipped", "Mirrored")}
	values := []string{"", "", positions[0], facing[0]}
	if existing != "" {
		cast, _ := v.parsed.Field("speakers")
		i := lookupRecord(cast, "id", existing)
		if i < 0 {
			return
		}
		role := record(cast.List[i])
		values[0], values[1] = existing, stringValue(role, "name")
		if pos := stringValue(role, "position"); pos != "" {
			values[2] = pos
		}
		if val, _ := role.Field("mirror"); val.Bool {
			values[3] = facing[1]
		}
	}
	v.ed.Ask(context.Question{Title: i18n.Tr("editor.dialogue.role", "Speaker"), Buttons: applyButtons(),
		Fields: []string{"ID", i18n.Tr("editor.dialogue.name_key", "Display name key"), i18n.Tr("editor.dialogue.placement", "Position"), i18n.Tr("editor.dialogue.facing", "Orientation")},
		Values: values, Choices: [][]string{nil, nil, positions, facing},
		Submit: func(input []string) {
			if len(input) != 4 {
				return
			}
			v.editErr = v.change(func(doc *aetext.Node) error {
				if rev != v.rev {
					return errors.New("dialogue: stale speaker edit")
				}
				id := strings.TrimSpace(input[0])
				cast, _ := doc.Field("speakers")
				if j := lookupRecord(cast, "id", id); j >= 0 && existing != id {
					return fmt.Errorf("duplicate speaker %q", id)
				}
				role := &aetext.Node{}
				i := lookupRecord(cast, "id", existing)
				if i >= 0 {
					role = record(cast.List[i])
				}
				role.SetField("id", aetext.String(id))
				role.SetField("name", aetext.String(strings.TrimSpace(input[1])))
				role.SetField("position", aetext.String(input[2]))
				role.SetField("mirror", aetext.Bool(input[3] == facing[1]))
				spec := aetext.Struct(role.Fields...)
				if i < 0 {
					cast.List = append(cast.List, spec)
				} else {
					cast.List[i] = spec
				}
				doc.SetField("speakers", aetext.List(cast.List...))
				for _, n := range doc.Blocks {
					if n.Head != "line" && n.Head != "choice" {
						continue
					}
					if existing != "" && stringValue(n, "speaker") == existing || existing == "" && attr(n) == line {
						n.SetField("speaker", aetext.String(id))
						if existing == "" {
							n.RemoveField("expressions")
							n.RemoveField("emotion")
						}
					}
				}
				return nil
			})
		},
	})
}
func applyButtons() []string {
	return []string{i18n.Tr("editor.dialogue.apply", "Apply"), i18n.Tr("editor.art.cancel", "Cancel")}
}

func (v *graphView) portraitDialog(role, expression string) {
	rev := v.rev
	cast, _ := v.parsed.Field("speakers")
	index := lookupRecord(cast, "id", role)
	if index < 0 || v.ed.Pipeline == nil {
		return
	}
	portraits, _ := record(cast.List[index]).Field("portraits")
	at := lookupRecord(portraits, "emotion", expression)
	empty := i18n.Tr("editor.dialogue.none", "None")
	sprite, anim := []string{}, []string{empty}
	objects := map[string]ids.AssetID{}
	for _, a := range v.ed.Pipeline.Assets() {
		if a.Error != "" {
			continue
		}
		switch a.Kind {
		case asset.ArtTexture, asset.ArtSpriteRegion:
			sprite = append(sprite, a.Path)
		case asset.ArtAnim:
			anim = append(anim, a.Path)
		default:
			continue
		}
		objects[a.Path] = a.ID
	}
	if len(sprite) == 0 {
		v.editErr = errors.New(i18n.Tr("editor.dialogue.add_sprite", "Import a portrait image in Assets first."))
		return
	}
	values := []string{expression, sprite[0], empty}
	if at >= 0 {
		cur := record(portraits.List[at])
		for i, key := range []string{"sprite", "clip"} {
			if ref, ok := cur.Field(key); ok {
				id, _ := ids.ParseAssetID(ref.Str)
				path, ok := v.ed.Pipeline.PathOf(id)
				if !ok || objects[path] != id {
					v.editErr = fmt.Errorf("unavailable %s %s", key, ref.Str)
					return
				}
				values[i+1] = path
			}
		}
	} else if len(portraits.List) == 0 {
		values[0] = "neutral"
	}
	v.ed.Ask(context.Question{Title: i18n.Tr("editor.dialogue.portrait", "Portrait"), Buttons: applyButtons(),
		Fields: []string{i18n.Tr("editor.dialogue.emotion", "Expression"), i18n.Tr("editor.dialogue.sprite", "Image"), i18n.Tr("editor.dialogue.clip", "Animation")},
		Values: values, Choices: [][]string{nil, sprite, anim}, Submit: func(input []string) {
			if len(input) != 3 {
				return
			}
			v.editErr = v.change(func(doc *aetext.Node) error {
				if v.rev != rev {
					return errors.New("dialogue: stale portrait edit")
				}
				next, _ := doc.Field("speakers")
				actor := record(next.List[index])
				list, _ := actor.Field("portraits")
				emotion := strings.TrimSpace(input[0])
				p := &aetext.Node{}
				p.SetField("emotion", aetext.String(emotion))
				for i, key := range []string{"sprite", "clip"} {
					path := input[i+1]
					if i == 1 && path == empty {
						continue
					}
					id, ok := v.ed.Pipeline.Lookup(path)
					if !ok || objects[path] != id {
						return fmt.Errorf("changed %s %q", key, path)
					}
					p.SetField(key, aetext.AssetRef(id.String()))
				}
				obj := aetext.Struct(p.Fields...)
				if at >= 0 {
					list.List[at] = obj
					for _, line := range doc.Blocks {
						if stringValue(line, "speaker") != role {
							continue
						}
						markers, _ := line.Field("expressions")
						for i, x := range markers.List {
							mark := record(x)
							if stringValue(mark, "emotion") == expression {
								mark.SetField("emotion", aetext.String(emotion))
								markers.List[i] = aetext.Struct(mark.Fields...)
							}
						}
						if stringValue(line, "emotion") == expression {
							line.SetField("emotion", aetext.String(emotion))
						}
					}
				} else {
					list.List = append(list.List, obj)
				}
				actor.SetField("portraits", aetext.List(list.List...))
				next.List[index] = aetext.Struct(actor.Fields...)
				doc.SetField("speakers", next)
				return nil
			})
		},
	})
}

func (v *graphView) rolePicker(c *column, n *aetext.Node) {
	ui := c.ui
	cast, _ := v.parsed.Field("speakers")
	id, role := attr(n), stringValue(n, "speaker")
	roles := []string{i18n.Tr("editor.dialogue.narration", "Narration")}
	for _, r := range cast.List {
		roles = append(roles, stringValue(record(r), "id"))
	}
	at := lookupRecord(cast, "id", role) + 1
	c.title(i18n.Tr("editor.dialogue.role", "Speaker"))
	if widgets.Combo(ui, ui.ID("actor:"+id), c.row(), &at, roles, false) {
		if at == 0 {
			v.editErr = v.assign(id, "", "")
		} else {
			v.editErr = v.assign(id, roles[at], "")
		}
		return
	}
	a, b := halves(c.row())
	if widgets.ButtonRect(ui, ui.ID("addRole"), a, i18n.Tr("editor.dialogue.add_role", "+ Speaker")) {
		v.roleDialog(id, "")
	}
	if at == 0 {
		return
	}
	if widgets.ButtonRect(ui, ui.ID("editRole"), b, i18n.Tr("editor.dialogue.edit", "Edit")) {
		v.roleDialog(id, role)
	}
	actor := record(cast.List[at-1])
	key := stringValue(actor, "name")
	if c.button("roleKey", key) {
		v.readLanguages()
		v.openKey(key)
	}
	portraits, _ := actor.Field("portraits")
	choices := []string{"neutral"}
	for _, p := range portraits.List {
		if name := stringValue(record(p), "emotion"); name != "neutral" {
			choices = append(choices, name)
		}
	}
	emotion := stringValue(n, "emotion")
	if emotion == "" {
		emotion = "neutral"
	}
	if !slices.Contains(choices, emotion) {
		choices = append(choices, emotion)
	}
	selected := slices.Index(choices, emotion)
	c.title(i18n.Tr("editor.dialogue.emotion", "Expression"))
	if widgets.Combo(ui, ui.ID("face:"+id), c.row(), &selected, choices, false) {
		v.editErr = v.assign(id, role, choices[selected])
		return
	}
	if c.button("newPortrait", i18n.Tr("editor.dialogue.new_portrait", "+ Portrait")) {
		v.portraitDialog(role, "")
	}
	if j := lookupRecord(portraits, "emotion", emotion); j >= 0 {
		if c.button("portrait", i18n.Tr("editor.dialogue.portrait", "Portrait")) {
			v.portraitDialog(role, emotion)
		}
		sprite, _ := record(portraits.List[j]).Field("sprite")
		if c.button("openArt", i18n.Tr("editor.dialogue.image", "Open image")) {
			resource, _ := ids.ParseAssetID(sprite.Str)
			_, v.editErr = v.ed.OpenAsset(resource)
		}
	}
}
