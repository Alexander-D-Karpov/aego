package dialogue

import (
	"fmt"

	"go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/captions"
)

// MaxLineCues bounds work per live dialogue. Long-form tracks live on media, not individual lines.
const MaxLineCues = 128

func (g *Graph) Captions(lineID string) *captions.Track {
	if i, ok := g.index[lineID]; ok {
		return g.nodes[i].captions
	}
	return nil
}

// SetCaptions encodes stable IR IDs and absolute ticks. Translated text remains in the locale table.
func SetCaptions(line *aetext.Node, track *captions.Track) error {
	if line.Head != "line" {
		return fmt.Errorf("captions need a dialogue line")
	}
	cues := track.Cues()
	items := make([]aetext.Value, len(cues))
	for i, c := range cues {
		n := &aetext.Node{}
		n.SetField("id", aetext.String(c.ID))
		n.SetField("start", aetext.Int(int64(c.Start)))
		n.SetField("end", aetext.Int(int64(c.End)))
		n.SetField("key", aetext.String(c.Key))
		if c.Sound {
			n.SetField("sound", aetext.Bool(true))
		}
		if c.Priority != 0 {
			n.SetField("priority", aetext.Int(int64(c.Priority)))
		}
		if c.Speaker != "" {
			n.SetField("speaker", aetext.String(c.Speaker))
		}
		if c.Region != "" {
			n.SetField("region", aetext.String(c.Region))
		}
		if c.Style != "" {
			n.SetField("style", aetext.String(c.Style))
		}
		if c.Clip != "" {
			n.SetField("clip", aetext.String(c.Clip))
		}
		items[i] = aetext.Struct(n.Fields...)
	}
	if len(items) == 0 {
		line.RemoveField("captions")
	} else {
		line.SetField("captions", aetext.List(items...))
	}
	return nil
}

// ShiftCaptions keeps the cue identities and validates the entire shifted track.
func ShiftCaptions(line *aetext.Node, ids []string, delta mediatime.Tick) error {
	t, err := readCues(line)
	if err != nil {
		return err
	}
	if t == nil || len(ids) == 0 {
		return fmt.Errorf("select at least one existing caption")
	}
	moved, err := t.Shift(ids, delta)
	if err != nil {
		return err
	}
	return SetCaptions(line, moved)
}

func readCues(b *aetext.Node) (*captions.Track, error) {
	v, ok := b.Field("captions")
	if !ok {
		return nil, nil
	}
	if v.Kind != aetext.VList || len(v.List) > MaxLineCues {
		return nil, fmt.Errorf("expected at most %d captions per line", MaxLineCues)
	}
	cues := make([]captions.Cue, len(v.List))
	regions := map[string]mediatime.Tick{}
	for i, obj := range v.List {
		n := &aetext.Node{Head: "cue", Fields: obj.Obj}
		if err := checkFields(n, false, "id", "key", "start", "end", "style", "region", "clip", "priority", "speaker", "sound"); err != nil {
			return nil, err
		}
		c := &cues[i]
		c.ID, c.Key = stringField(n, "id"), stringField(n, "key")
		start, _ := n.Field("start")
		end, _ := n.Field("end")
		if obj.Kind != aetext.VStruct || !validID(c.ID) || !validID(c.Key) || start.Kind != aetext.VInt || end.Kind != aetext.VInt {
			return nil, fmt.Errorf("caption %d needs ID, translation key, start and end ticks", i)
		}
		c.Start, c.End = mediatime.Tick(start.Int), mediatime.Tick(end.Int)
		for _, f := range obj.Obj {
			x := f.Value
			switch f.Name {
			case "sound":
				if x.Kind != aetext.VBool {
					return nil, fmt.Errorf("cue %q sound expects a boolean", c.ID)
				}
				c.Sound = x.Bool
			case "priority":
				if x.Kind != aetext.VInt || x.Int < -32768 || x.Int > 32767 {
					return nil, fmt.Errorf("cue %q priority out of range", c.ID)
				}
				c.Priority = int(x.Int)
			case "style", "speaker", "region", "clip":
				if x.Kind != aetext.VString || !validID(x.Str) {
					return nil, fmt.Errorf("cue %q needs a valid %s", c.ID, f.Name)
				}
			}
		}
		c.Speaker, c.Clip = stringField(n, "speaker"), stringField(n, "clip")
		c.Region, c.Style = stringField(n, "region"), stringField(n, "style")
		if c.Region != "" && c.Region != "bottom" && c.Region != "top" {
			return nil, fmt.Errorf("cue %q region must be top or bottom", c.ID)
		}
		if c.Style != "" && c.Style != "start" && c.Style != "center" && c.Style != "end" {
			return nil, fmt.Errorf("cue %q style must be start, center or end", c.ID)
		}
	}
	track, err := captions.Prepare(cues)
	if err != nil {
		return nil, err
	}
	for _, c := range track.Cues() {
		region := c.Region
		if region == "" {
			region = "bottom"
		}
		if c.Start < regions[region] {
			return nil, fmt.Errorf("cue %q overlaps another caption in the %s region", c.ID, region)
		}
		regions[region] = c.End
	}
	return track, nil
}
