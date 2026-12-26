package audio

import (
	"errors"
	"fmt"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/engine/problems"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/modules/audio/core/mix"
)

const NameScore = ID + ".MusicScore"
const maxStems = 16

type SectionMix uint8

const (
	MixInherit SectionMix = iota
	MixConversation
	MixRoom
	MixPause
)

var sectionMixes = []string{"inherit", "conversation", "room", "pause"}

// Section IDs are unique across themes. All authored positions count source frames per channel.
type MusicSection struct {
	ID       string     `aego:"id"`
	Theme    string     `aego:"theme"`
	Snapshot SectionMix `aego:"snapshot"`
	MilliBPM int32      `aego:"milliBPM"`
	Beats    int32      `aego:"beats"`
	Unit     int32      `aego:"unit"`
	First    int64      `aego:"first"`
	Intro    ClipRef    `aego:"intro"`
	Outro    ClipRef    `aego:"outro"`
}

type MusicStem struct {
	Section string  `aego:"section"`
	ID      string  `aego:"id"`
	Output  string  `aego:"output"`
	Clip    ClipRef `aego:"clip"`
	Gain    float32 `aego:"gain"`
	Enabled bool    `aego:"enabled"`
}

type MusicMarker struct {
	Section string `aego:"section"`
	Name    string `aego:"name"`
	Frame   int64  `aego:"frame"`
}

type MusicTransition struct {
	From     string  `aego:"from"`
	To       string  `aego:"to"`
	Boundary string  `aego:"boundary"`
	Curve    string  `aego:"curve"`
	Fade     float32 `aego:"fade"`
	Bridge   ClipRef `aego:"bridge"`
}

type MusicScore struct {
	Entry       string            `aego:"entry"`
	Sections    []MusicSection    `aego:"sections"`
	Stems       []MusicStem       `aego:"stems"`
	Markers     []MusicMarker     `aego:"markers"`
	Transitions []MusicTransition `aego:"transitions"`
}

func DefaultScore() MusicScore {
	return MusicScore{Entry: "main", Sections: []MusicSection{{ID: "main", Theme: "default", MilliBPM: 120000, Beats: 4, Unit: 4}}, Stems: []MusicStem{{Section: "main", ID: "base", Gain: 1, Enabled: true}}}
}

func registerScore(r *module.Registry) error {
	if err := errors.Join(
		module.Enum[SectionMix](r, ID+".SectionMix", enumOf(sectionMixes)...),
		module.Struct[MusicSection](r, schema.Name(ID+".MusicSection"), schema.FieldDoc("snapshot", "Mixer preset held while this section plays. Inherit releases the previous section preset."), schema.FieldDoc("milliBPM", "Tempo in thousandths of a denominator note per minute."), schema.FieldDoc("first", "Source frame of the first downbeat, excluding the intro.")),
		module.Struct[MusicStem](r, schema.Name(ID+".MusicStem"), schema.ChoicesFrom("output", RoutingID, "buses")),
		module.Struct[MusicMarker](r, schema.Name(ID+".MusicMarker")),
		module.Struct[MusicTransition](r, schema.Name(ID+".MusicTransition"), schema.FieldDoc("boundary", "now, beat, bar, outro or the name of a marker."), schema.FieldDoc("curve", "cut, fade or crossfade. Crossfade uses equal power.")),
	); err != nil {
		return err
	}
	return module.DataType[MusicScore](r, schema.Name(NameScore),
		schema.Doc("An adaptive score with synchronized looping layers and quantized section changes."),
		schema.FieldDoc("entry", "Initial section ID."),
		schema.FieldDoc("sections", "Sections grouped by theme, each with its own meter and tempo."),
		schema.FieldDoc("stems", "Tracks in each section, including layers that start muted."),
		schema.FieldDoc("markers", "Named exit points within a repeating interval, in source frames."),
		schema.FieldDoc("transitions", "Allowed changes from one section to another. Fade is in seconds."),
	).Display("Music Score").Icon("audio.score").Category(Category).Default(DefaultScore).Validate(func(score *MusicScore) []problems.Diagnostic {
		if err := score.Check(nil, nil); err != nil {
			return []problems.Diagnostic{diag(CodeScore, problems.Error, err.Error())}
		}
		return nil
	}).Err()
}

type sectionLoop struct {
	rate               int
	frames, start, end int64
}

func scoreKey(s string) bool { return len(s) > 0 && len(s) <= 96 && strings.TrimSpace(s) == s }

func (a MusicSection) grid(rate int, start uint64) mix.BeatGrid {
	return mix.BeatGrid{Rate: rate, MilliBPM: int(a.MilliBPM), Beats: int(a.Beats), Unit: int(a.Unit), First: start}
}

// Check also verifies effective loop ranges and project routes when artifact readers are supplied.
func (m *MusicScore) Check(read func(ids.AssetID) (*asset.AudioArtifact, error), output func(string) bool) error {
	if m == nil || len(m.Sections) == 0 || len(m.Sections) > 128 || len(m.Stems) > 128*maxStems || len(m.Markers) > 4096 || len(m.Transitions) > 4096 {
		return errors.New("audio: invalid score size")
	}
	sections := make(map[string]bool)
	names := make(map[[2]string]bool)
	loops := make(map[string]sectionLoop)
	count := make(map[string]int)
	oneShot := func(clip ClipRef) error {
		if read == nil || clip.IsZero() {
			return nil
		}
		a, err := read(clip.ID)
		if err != nil {
			return err
		}
		if a == nil || a.Loop || a.Frames <= 0 || a.Rate <= 0 || a.Frames > int64(a.Rate)*600 {
			return fmt.Errorf("audio: %s must be a finite intro, bridge or outro up to ten minutes", clip.ID.Short())
		}
		return nil
	}
	for _, x := range m.Sections {
		if _, ok := x.grid(48000, 0).Next(0, false); !ok || !scoreKey(x.ID) || sections[x.ID] || x.First < 0 || len(x.Theme) > 96 {
			return fmt.Errorf("audio: invalid section ID, tempo or meter in %q", x.ID)
		}
		if int(x.Snapshot) >= len(sectionMixes) {
			return fmt.Errorf("audio: invalid snapshot in section %q", x.ID)
		}
		if output != nil && x.Snapshot != MixInherit {
			preset, _ := SnapshotPreset(sectionMixes[x.Snapshot])
			for _, level := range preset.Levels {
				if !output(level.Bus) {
					return fmt.Errorf("audio: snapshot in %q uses missing bus %q", x.ID, level.Bus)
				}
			}
		}
		sections[x.ID] = true
		if err := oneShot(x.Intro); err != nil {
			return err
		}
		if err := oneShot(x.Outro); err != nil {
			return err
		}
	}
	if !sections[m.Entry] {
		return fmt.Errorf("audio: unknown entry section %q", m.Entry)
	}
	for _, s := range m.Stems {
		key := [2]string{s.Section, s.ID}
		count[s.Section]++
		if !sections[s.Section] || !scoreKey(s.ID) || names[key] || s.Clip.IsZero() || !(s.Gain >= 0 && s.Gain <= 2) || count[s.Section] > maxStems {
			return fmt.Errorf("audio: invalid or duplicate stem %q in %q", s.ID, s.Section)
		}
		names[key] = true
		if output != nil && s.Output != "" && !output(s.Output) {
			return fmt.Errorf("audio: stem %q uses missing output bus %q", s.ID, s.Output)
		}
		if read == nil {
			continue
		}
		a, err := read(s.Clip.ID)
		if err != nil {
			return err
		}
		if a == nil || a.Rate < 8000 || a.Rate > 384000 || a.Frames <= 0 || a.Frames > 1<<40 {
			return fmt.Errorf("audio: invalid recording for stem %q", s.ID)
		}
		l := sectionLoop{int(a.Rate), a.Frames, a.LoopStart, a.LoopEnd}
		if l.start == 0 && l.end == 0 {
			l.end = l.frames
		}
		if l.start < 0 || l.start >= l.end || l.end > l.frames {
			return fmt.Errorf("audio: invalid loop on %q", s.ID)
		}
		if old, ok := loops[s.Section]; ok && old != l {
			return fmt.Errorf("audio: stem %q has a different rate, length or loop from section %q", s.ID, s.Section)
		}
		loops[s.Section] = l
	}
	for _, x := range m.Sections {
		if count[x.ID] == 0 || read != nil && x.First >= loops[x.ID].end {
			return fmt.Errorf("audio: missing stem or misplaced downbeat in %q", x.ID)
		}
	}
	clear(names)
	for _, p := range m.Markers {
		k := [2]string{p.Section, p.Name}
		l := loops[p.Section]
		if !sections[p.Section] || !scoreKey(p.Name) || reservedBoundary(p.Name) || names[k] || p.Frame < l.start || read != nil && p.Frame >= l.end {
			return fmt.Errorf("audio: invalid or duplicate loop marker %q in %q", p.Name, p.Section)
		}
		names[k] = true
	}
	edges := make(map[[2]string]bool)
	for _, t := range m.Transitions {
		k := [2]string{t.From, t.To}
		if !sections[t.From] || !sections[t.To] || t.From == t.To || edges[k] || !reservedBoundary(t.Boundary) && !names[[2]string{t.From, t.Boundary}] ||
			(t.Curve != "cut" && t.Curve != "fade" && t.Curve != "crossfade") || !(t.Fade >= 0 && t.Fade <= 60) {
			return fmt.Errorf("audio: invalid transition %q to %q", t.From, t.To)
		}
		if t.Boundary == "outro" && m.section(t.From).Outro.IsZero() {
			return fmt.Errorf("audio: missing outro for %q", t.From)
		}
		if err := oneShot(t.Bridge); err != nil {
			return err
		}
		edges[k] = true
	}
	return nil
}

func reservedBoundary(s string) bool { return s == "now" || s == "beat" || s == "bar" || s == "outro" }
func (m *MusicScore) section(id string) MusicSection {
	for _, x := range m.Sections {
		if x.ID == id {
			return x
		}
	}
	return MusicSection{}
}
