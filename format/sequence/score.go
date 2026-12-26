package sequence

import (
	"cmp"
	"crypto/sha256"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"go.akarpov.ru/aego/core/curve"
	"go.akarpov.ru/aego/core/ids"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/format/aetext"
)

const (
	Version       = 1
	MaxTracks     = 256
	MaxClips      = 32768
	MaxKeys       = 131072
	MaxEvents     = 32768
	MaxRoles      = 256
	MaxIterations = 1024
	MaxBatch      = 64
	MaxSource     = 16 << 20
)

type Role struct {
	ID, Kind string
	Optional bool
}

type Key struct {
	At      media.Tick
	Value   float32
	Ease    curve.Easing
	Bezier  bool
	Tangent curve.Tangent
	In, Out float32
}

type RoleMap struct{ Child, Parent string }

type AudioMix struct {
	Bus     string
	Pan     float32
	Spatial bool
}

type Clip struct {
	MuteVideo       bool
	Mix             AudioMix
	Bindings        []RoleMap
	ID              string
	Window          Window
	Asset           ids.AssetID
	Key             string
	Events          string
	FadeIn, FadeOut media.Tick
	Keys            []Key
}

type Track struct {
	ID, Kind, Role, Property string
	Priority                 int
	Muted                    bool
	Clips                    []Clip
}

// Marker order is independent of visual track order. All writes in a group share one commit.
type Marker struct {
	Dialogue                                     ids.AssetID
	branchSlot, choiceSlot                       uint8
	receipt                                      string
	actor                                        string
	presentation                                 bool
	ID, Kind, Group, Scope, Target, Branch, When string
	At                                           media.Tick
	Order                                        int
	Value, Equals                                aetext.Value
	Choices                                      []string
}

type Score struct {
	Duration   media.Tick
	Rate       media.Rate
	Iterations int
	Unscaled   bool
	Roles      []Role
	Tracks     []Track
	Markers    []Marker
}

type Program struct {
	plan            *playbackPlan
	unlinked        bool
	score           Score
	revision, route [32]byte
}

func (p *Program) Revision() [32]byte   { return p.revision }
func (p *Program) Duration() media.Tick { return p.score.Duration }
func (p *Program) Unscaled() bool       { return p.score.Unscaled }
func (p *Program) Rate() media.Rate     { return p.score.Rate }
func (p *Program) Roles() []Role        { return slices.Clone(p.score.Roles) }

func valid(s string) bool {
	if len(s) < 1 || len(s) > 96 {
		return false
	}
	for _, r := range s {
		if r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '.' {
			continue
		}
		return false
	}
	return true
}

const receiptPrefix = "_sequence_"

func validFact(s string) bool {
	return valid(s) && (s[0] == '_' || s[0] >= 'a' && s[0] <= 'z' || s[0] >= 'A' && s[0] <= 'Z') && !strings.Contains(s, "-") && !strings.HasPrefix(s, receiptPrefix)
}

func scalar(v aetext.Value) bool {
	if len(v.Obj) != 0 || len(v.List) != 0 {
		return false
	}
	switch v.Kind {
	case aetext.VString:
		return utf8.ValidString(v.Str) && len(v.Str) <= 1024
	case aetext.VBool, aetext.VInt:
		return true
	case aetext.VFloat:
		return !math.IsNaN(v.Float) && !math.IsInf(v.Float, 0)
	}
	return false
}

// RoleKind returns the binding type required by a track, or an empty string for unknown tracks.
func RoleKind(track string) string {
	switch track {
	case "shot":
		return "shot"
	case "pose", "property", "animClip":
		return "actor"
	case "sound", "music":
		return "bus"
	case "voice", "dialogue", "subtitle", "overlay", "video":
		return "screen"
	case "nested":
		return "sequence"
	}
	return ""
}

func keySort(a, b Key) int { return cmp.Compare(a.At, b.At) }

func Compile(s Score) (*Program, error) {
	if s.Duration <= 0 || s.Rate.Num == 0 || s.Rate.Den == 0 || uint64(s.Rate.Num) > uint64(s.Rate.Den)*1000 || s.Iterations < 1 || s.Iterations > MaxIterations {
		return nil, fmt.Errorf("sequence: invalid duration, frame rate or iteration count")
	}
	if _, err := s.Rate.Nearest(s.Duration); err != nil {
		return nil, err
	}
	if len(s.Tracks) > MaxTracks || len(s.Roles) > MaxRoles || len(s.Markers) > MaxEvents {
		return nil, fmt.Errorf("sequence: role, track or marker limit exceeded")
	}
	taken := map[string]bool{}
	register := func(id string) error {
		if !valid(id) || taken[id] {
			return fmt.Errorf("sequence: invalid or repeated ID %q", id)
		}
		taken[id] = true
		return nil
	}
	s.Roles = slices.Clone(s.Roles)
	roles := map[string]string{}
	for _, r := range s.Roles {
		if err := register(r.ID); err != nil {
			return nil, err
		}
		switch r.Kind {
		case "actor", "shot", "screen", "bus", "output", "sequence":
		default:
			return nil, fmt.Errorf("sequence: unsupported role %q", r.Kind)
		}
		roles[r.ID] = r.Kind
	}
	type channel struct {
		role, property string
		priority       int
	}
	type placement struct {
		start, end  media.Tick
		track, clip string
	}
	layers := map[channel][]placement{}
	s.Tracks = slices.Clone(s.Tracks)
	clips, keys, bindings := 0, 0, 0
	needsLink := false
	for i := range s.Tracks {
		t := &s.Tracks[i]
		if err := register(t.ID); err != nil {
			return nil, err
		}
		if RoleKind(t.Kind) == "" || roles[t.Role] != RoleKind(t.Kind) || !valid(t.Property) || t.Priority < -32768 || t.Priority > 32767 {
			return nil, fmt.Errorf("sequence: track %q needs a compatible role, property and signed 16-bit priority", t.ID)
		}
		if len(t.Clips) > MaxClips-clips {
			return nil, fmt.Errorf("sequence: clip limit exceeded")
		}
		clips += len(t.Clips)
		t.Clips = slices.Clone(t.Clips)
		slices.SortFunc(t.Clips, func(a, b Clip) int { return cmp.Compare(a.Window.Start, b.Window.Start) })
		lane := channel{t.Role, t.Property, t.Priority}
		for j := range t.Clips {
			c := &t.Clips[j]
			if err := register(c.ID); err != nil {
				return nil, err
			}
			if c.MuteVideo && t.Kind != "video" {
				return nil, fmt.Errorf("clip %q: muteVideo requires a video track", c.ID)
			}
			if c.Mix != (AudioMix{}) {
				if t.Kind != "sound" && t.Kind != "music" && t.Kind != "voice" ||
					!(c.Mix.Pan >= -1 && c.Mix.Pan <= 1) || c.Mix.Spatial && c.Mix.Pan != 0 ||
					c.Mix.Bus != "" && (!valid(c.Mix.Bus) || len(c.Mix.Bus) > 48) {
					return nil, fmt.Errorf("clip %q: invalid bus, pan or spatial target", c.ID)
				}
			}
			if c.Events != "" && (t.Kind != "animClip" || c.Events != "all" && c.Events != "gameplay" && c.Events != "presentation") {
				return nil, fmt.Errorf("clip %q: invalid animation event policy %q", c.ID, c.Events)
			}
			if t.Kind == "nested" || c.Events != "" {
				needsLink = true
			}
			if len(c.Bindings) > 0 {
				if t.Kind != "nested" || len(c.Bindings) > MaxRoles || len(c.Bindings) > MaxKeys-bindings {
					return nil, fmt.Errorf("unexpected or oversized bindings on %q", c.ID)
				}
				bindings += len(c.Bindings)
				c.Bindings = slices.Clone(c.Bindings)
				slices.SortFunc(c.Bindings, func(a, b RoleMap) int { return strings.Compare(a.Child, b.Child) })
				for k, b := range c.Bindings {
					if !valid(b.Child) || roles[b.Parent] == "" || k > 0 && c.Bindings[k-1].Child == b.Child {
						return nil, fmt.Errorf("invalid role map on %q for %q", c.ID, b.Child)
					}
				}
			}
			w := c.Window
			if err := w.Valid(); err != nil {
				return nil, fmt.Errorf("clip %q: %w", c.ID, err)
			}
			if w.End > s.Duration || c.FadeIn < 0 || c.FadeOut < 0 || c.FadeIn > w.End-w.Start || c.FadeOut > w.End-w.Start {
				return nil, fmt.Errorf("track %q clip %q exceeds its interval [%d,%d), duration %d, fades %d/%d", t.ID, c.ID, w.Start, w.End, s.Duration, c.FadeIn, c.FadeOut)
			}
			if j > 0 && t.Clips[j-1].Window.End > w.Start {
				return nil, fmt.Errorf("overlap on track %q at %q", t.ID, c.ID)
			}
			if !t.Muted {
				layers[lane] = append(layers[lane], placement{w.Start, w.End, t.ID, c.ID})
			}
			if len(c.Keys) > MaxKeys-keys {
				return nil, fmt.Errorf("sequence: key limit exceeded")
			}
			keys += len(c.Keys)
			if len(c.Key) > 256 || !utf8.ValidString(c.Key) {
				return nil, fmt.Errorf("invalid text key on %q", c.ID)
			}
			switch t.Kind {
			case "property", "pose", "overlay":
				if len(c.Keys) == 0 {
					return nil, fmt.Errorf("clip %q needs keys", c.ID)
				}
			case "subtitle":
				if c.Key == "" {
					return nil, fmt.Errorf("caption %q needs a translation key", c.ID)
				}
			case "animClip", "sound", "voice", "music", "video", "nested", "dialogue":
				if c.Asset.IsZero() {
					return nil, fmt.Errorf("clip %q needs an asset", c.ID)
				}
			}
			c.Keys = slices.Clone(c.Keys)
			slices.SortFunc(c.Keys, keySort)
			for k, key := range c.Keys {
				if key.Tangent > curve.TangentFree || !(key.In >= -1e12 && key.In <= 1e12) || !(key.Out >= -1e12 && key.Out <= 1e12) || key.Bezier && key.Ease != curve.Linear || key.At < 0 || key.Ease >= curve.EasingCount || !(key.Value >= -1e12 && key.Value <= 1e12) || k > 0 && c.Keys[k-1].At == key.At {
					return nil, fmt.Errorf("invalid or duplicate key on %q", c.ID)
				}
			}
		}
	}
	for _, t := range s.Tracks {
		lane := channel{t.Role, t.Property, t.Priority}
		ws := layers[lane]
		delete(layers, lane)
		slices.SortStableFunc(ws, func(a, b placement) int { return cmp.Compare(a.start, b.start) })
		for i := 1; i < len(ws); i++ {
			left, right := ws[i-1], ws[i]
			if right.start < left.end {
				return nil, fmt.Errorf("ambiguous priority %d for %s.%s, tracks %q/%q clips %q/%q overlap [%d,%d), change priority or trim one clip", t.Priority, t.Role, t.Property, left.track, right.track, left.clip, right.clip, right.start, min(left.end, right.end))
			}
		}
	}
	slices.SortFunc(s.Tracks, func(a, b Track) int {
		if c := strings.Compare(a.Role, b.Role); c != 0 {
			return c
		}
		if c := strings.Compare(a.Property, b.Property); c != 0 {
			return c
		}
		if c := cmp.Compare(b.Priority, a.Priority); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	s.Markers = slices.Clone(s.Markers)
	slices.SortFunc(s.Markers, func(a, b Marker) int {
		if c := cmp.Compare(a.At, b.At); c != 0 {
			return c
		}
		return cmp.Compare(a.Order, b.Order)
	})
	groups := map[string]bool{}
	groupSize := 0
	answers, payloadBytes := 0, 0
	for i := range s.Markers {
		m := &s.Markers[i]
		answers += len(m.Choices)
		payloadBytes += len(m.Value.Str) + len(m.Equals.Str)
		if answers > MaxEvents || payloadBytes > MaxSource {
			return nil, fmt.Errorf("sequence: marker payload limit exceeded")
		}
		if err := register(m.ID); err != nil {
			return nil, err
		}
		if m.At < 0 || m.At > s.Duration || m.Order < 0 || m.Order > math.MaxInt32 || i > 0 && s.Markers[i-1].At == m.At && s.Markers[i-1].Order == m.Order {
			return nil, fmt.Errorf("ambiguous or out-of-bounds marker %q", m.ID)
		}
		if m.Branch != "" && !valid(m.Branch) || m.When != "" && (!validFact(m.When) || !scalar(m.Equals)) || m.When == "" && m.Equals.Kind != aetext.VInvalid {
			return nil, fmt.Errorf("invalid condition on marker %q", m.ID)
		}
		if !valid(m.Target) {
			return nil, fmt.Errorf("marker %q needs a target", m.ID)
		}
		if m.Kind != "choice" && len(m.Choices) != 0 {
			return nil, fmt.Errorf("unexpected answers on %q", m.ID)
		}
		if !m.Dialogue.IsZero() && m.Kind != "request" {
			return nil, fmt.Errorf("marker %q: only a request can wait for dialogue", m.ID)
		}
		switch m.Kind {
		case "set", "add":
			if !validFact(m.Target) || !scalar(m.Value) || m.Kind == "add" && m.Value.Kind != aetext.VInt || !valid(m.Group) || !slices.Contains([]string{"attempt", "run", "iteration", "world"}, m.Scope) {
				return nil, fmt.Errorf("invalid assignment or scope on %q", m.ID)
			}
			if i > 0 && s.Markers[i-1].Group == m.Group {
				prev := &s.Markers[i-1]
				if m.At != prev.At || m.Scope != prev.Scope || m.Branch != prev.Branch {
					return nil, fmt.Errorf("inconsistent commit group %q", m.Group)
				}
				groupSize++
			} else {
				if groups[m.Group] {
					return nil, fmt.Errorf("split commit group %q", m.Group)
				}
				groups[m.Group] = true
				groupSize = 1
			}
			if groupSize > MaxBatch {
				return nil, fmt.Errorf("commit group %q exceeds %d writes", m.Group, MaxBatch)
			}
		case "choice", "request", "signal":
			if m.Group != "" || m.Scope != "" {
				return nil, fmt.Errorf("unsupported group or scope on %q", m.ID)
			}
			if m.Kind == "choice" {
				if len(m.Choices) == 0 || len(m.Choices) > 64 || m.Value.Kind != aetext.VInvalid {
					return nil, fmt.Errorf("choice %q needs 1..64 answers", m.ID)
				}
				m.Choices = slices.Clone(m.Choices)
				for k, name := range m.Choices {
					if !valid(name) || slices.Contains(m.Choices[:k], name) {
						return nil, fmt.Errorf("invalid or duplicate answer on %q", m.ID)
					}
				}
			} else if m.Value.Kind != aetext.VInvalid && !scalar(m.Value) {
				return nil, fmt.Errorf("invalid payload on %q", m.ID)
			}
		default:
			return nil, fmt.Errorf("unregistered operation %q on %q", m.Kind, m.ID)
		}
	}
	p := &Program{score: s, unlinked: needsLink}
	doc := p.document()
	blob := aetext.EncodeAESC(doc)
	if len(blob) > MaxSource {
		return nil, fmt.Errorf("sequence: prepared document exceeds size limit")
	}
	p.revision = sha256.Sum256(blob)
	p.route = p.revision
	if len(s.Markers) > 0 {
		for _, m := range doc.Blocks {
			if m.Head != "marker" {
				continue
			}
			m.RemoveField("at")
			if choices, ok := m.Field("choices"); ok {
				slices.SortFunc(choices.List, func(a, b aetext.Value) int { return strings.Compare(a.Str, b.Str) })
			}
		}
		p.route = sha256.Sum256(aetext.EncodeAESC(doc))
	}
	return p, nil
}

type Sample struct {
	MuteVideo                              bool
	Mix                                    AudioMix
	Speed                                  float64
	Track, Clip, Kind, Role, Property, Key string
	Asset                                  ids.AssetID
	Source                                 media.Tick
	Value, Weight                          float32
}

func valueAt(keys []Key, at media.Tick) float32 {
	i := sort.Search(len(keys), func(i int) bool { return keys[i].At > at })
	if i == 0 {
		return keys[0].Value
	}
	a := keys[i-1]
	if i == len(keys) || a.Ease == curve.None {
		return a.Value
	}
	b := keys[i]
	t := float32(float64(at-a.At) / float64(b.At-a.At))
	if a.Bezier {
		return curve.Hermite(t, float32(float64(b.At-a.At)/float64(media.Second)), a.Value, b.Value, a.Out, b.In)
	}
	return a.Value + (b.Value-a.Value)*curve.Ease(a.Ease, t)
}

// Evaluate samples presentation only. It cannot dispatch even when scrubbing through markers.
func (p *Program) Evaluate(dst []Sample, at media.Tick) []Sample {
	return p.EvaluateSolo(dst, at, "")
}

// EvaluateSolo restricts presentation to a single unmuted track before resolving priorities.
func (p *Program) EvaluateSolo(dst []Sample, at media.Tick, solo string) []Sample {
	dst = dst[:0]
	if at < 0 || at >= p.score.Duration {
		return dst
	}
	if p.plan != nil {
		return p.plan.evaluate(dst, at, solo)
	}
	var role, property string
	for i := range p.score.Tracks {
		t := &p.score.Tracks[i]
		if t.Muted || solo != "" && solo != t.ID || t.Role == role && t.Property == property {
			continue
		}
		j := sort.Search(len(t.Clips), func(j int) bool { return t.Clips[j].Window.End > at })
		if j == len(t.Clips) {
			continue
		}
		c := &t.Clips[j]
		s, ok := sampleClip(t, c, at)
		if !ok {
			continue
		}
		role, property = t.Role, t.Property
		dst = append(dst, s)
	}
	return dst
}

func sampleClip(t *Track, c *Clip, at media.Tick) (Sample, bool) {
	pos, err := c.Window.Sample(at)
	if err != nil {
		return Sample{}, false
	}
	s := Sample{MuteVideo: c.MuteVideo, Mix: c.Mix, Speed: float64(c.Window.Speed.Num) / float64(c.Window.Speed.Den), Track: t.ID, Clip: c.ID, Kind: t.Kind, Role: t.Role, Property: t.Property, Key: c.Key, Asset: c.Asset, Source: pos, Value: 1, Weight: 1}
	if len(c.Keys) > 0 {
		s.Value = valueAt(c.Keys, pos)
	}
	s.Weight = clipWeight(c, at)
	return s, true
}

func clipWeight(c *Clip, at media.Tick) float32 {
	weight := float32(1)
	if c.FadeIn > 0 && at-c.Window.Start < c.FadeIn {
		weight = float32(at-c.Window.Start) / float32(c.FadeIn)
	}
	if c.FadeOut > 0 && c.Window.End-at < c.FadeOut {
		weight = min(weight, float32(c.Window.End-at)/float32(c.FadeOut))
	}
	return weight
}

func (p *Program) OptionalRole(id string) bool {
	for _, role := range p.score.Roles {
		if role.ID == id {
			return role.Optional
		}
	}
	return false
}
