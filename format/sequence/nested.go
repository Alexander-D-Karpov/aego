package sequence

import (
	"cmp"
	"crypto/sha256"
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/core/ids"
	media "go.akarpov.ru/aego/core/mediatime"
)

// Each nested window keeps its own fractional phase. Combining rates and rounding once would change boundary ticks.
type subWindow struct {
	clip   *Clip
	origin media.Tick
}
type boundLane struct {
	track         *Track
	path          []subWindow
	role, id, top string
	priority      int
}
type playbackPlan struct {
	lanes   []boundLane
	markers []Marker
	answers [MaxSubChoices][]string
}

func (p *Program) matches(m Marker, s *State) bool {
	if m.Branch == "" {
		return true
	}
	if m.branchSlot == 0 {
		return s.Branch == m.Branch
	}
	i := m.branchSlot - 1
	n := s.Answers[i]
	return n != 0 && int(n) <= len(p.plan.answers[i]) && p.plan.answers[i][n-1] == m.Branch
}

func (p *Program) events() []Marker {
	if p.plan != nil {
		return p.plan.markers
	}
	return p.score.Markers
}

func (plan *playbackPlan) evaluate(dst []Sample, at media.Tick, solo string) []Sample {
	var role, property string
	for _, b := range plan.lanes {
		t := b.track
		if solo != "" && b.top != solo || role == b.role && property == t.Property {
			continue
		}
		now, weight, speed := at, float32(1), 1.0
		for _, w := range b.path {
			if now < w.clip.Window.Start || now >= w.clip.Window.End {
				now = -1
				break
			}
			weight *= clipWeight(w.clip, now)
			speed *= float64(w.clip.Window.Speed.Num) / float64(w.clip.Window.Speed.Den)
			cursor, _, err := w.clip.Window.boundary(now)
			if err != nil || cursor < w.origin {
				now = -1
				break
			}
			now = cursor - w.origin
			if w.clip.Window.Loop > 0 && now >= w.clip.Window.Loop {
				now = -1
				break
			}
		}
		if now < 0 {
			continue
		}
		j := sort.Search(len(t.Clips), func(i int) bool { return t.Clips[i].Window.End > now })
		if j == len(t.Clips) {
			continue
		}
		s, ok := sampleClip(t, &t.Clips[j], now)
		if !ok {
			continue
		}
		role, property = b.role, t.Property
		s.Track, s.Role, s.Weight = b.id, role, s.Weight*weight
		s.Speed *= speed
		dst = append(dst, s)
	}
	return dst
}

func (w subWindow) project(t media.Tick) media.Tick {
	c := w.clip.Window
	if math.MaxInt64-w.origin < t {
		return c.End
	}
	target := w.origin + t
	lo, hi := c.Start, c.End
	for lo < hi {
		mid := lo + (hi-lo)/2
		source, _, _ := c.boundary(mid)
		if source < target {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return lo
}

func project(path []subWindow, t media.Tick) media.Tick {
	for i := len(path) - 1; i >= 0; i-- {
		t = path[i].project(t)
	}
	return t
}

func (p *Program) mapRoles(clip *Clip, child *Program, outer map[string]string) (map[string]string, error) {
	types := make(map[string]Role, len(p.score.Roles))
	for _, r := range p.score.Roles {
		types[r.ID] = r
	}
	requested := make(map[string]string, len(clip.Bindings))
	for _, m := range clip.Bindings {
		requested[m.Child] = m.Parent
	}
	roles := make(map[string]string, len(child.score.Roles))
	for _, r := range child.score.Roles {
		if r.Kind == "sequence" {
			continue
		}
		name, explicit := requested[r.ID]
		if explicit {
			delete(requested, r.ID)
		} else {
			name = r.ID
		}
		parent, ok := types[name]
		if !explicit && r.Optional && (!ok || outer[name] == "") {
			continue
		}
		if !ok || parent.Kind != r.Kind || !r.Optional && (parent.Optional || outer[name] == "") {
			return nil, fmt.Errorf("sequence clip %q needs a compatible %s role for %q", clip.ID, r.Kind, r.ID)
		}
		roles[r.ID] = outer[name]
	}
	if len(requested) > 0 {
		return nil, fmt.Errorf("sequence clip %q maps an unknown child role", clip.ID)
	}
	return roles, nil
}

// Link resolves a bounded tree before playback. Prepared source bytes remain independent of the playback plan.
func (p *Program) Link(id ids.AssetID, src Source) (*Program, error) {
	if !p.unlinked {
		return p, nil
	}
	sources := map[ids.AssetID]*Program{}
	if err := p.visitAssets(id, src, nil, sources); err != nil {
		return nil, err
	}
	hash := sha256.New()
	hash.Write(p.revision[:])
	route := sha256.New()
	route.Write(p.route[:])
	roles := map[string]string{}
	for _, r := range p.score.Roles {
		roles[r.ID] = r.ID
	}
	plan := &playbackPlan{}
	var animations animationTable
	slots := 0
	work := MaxClips + MaxTracks + MaxEvents + MaxKeys
	type channel struct {
		role, property string
		priority       int
	}
	type interval struct {
		channel
		start, end media.Tick
	}
	var intervals []interval
	var add func(*Program, map[string]string, []subWindow, string, string, int) error
	add = func(q *Program, roles map[string]string, path []subWindow, prefix, top string, priority int) error {
		work -= 1 + len(q.score.Tracks) + len(q.score.Markers) + len(q.score.Roles)
		if work < 0 {
			return fmt.Errorf("sequence: expanded work limit exceeded")
		}
		if len(path) > 0 {
			hash.Write(q.revision[:])
			route.Write(q.route[:])
		}
		var slot uint8
		for _, m := range q.score.Markers {
			if len(path) > 0 {
				t := m.At
				inside := true
				for i := len(path) - 1; i >= 0; i-- {
					w := path[i]
					c := w.clip.Window
					end, phase, _ := c.boundary(c.End)
					// A terminal event belongs to the outgoing clip. Other out points belong to the next clip.
					if t > math.MaxInt64-w.origin || t+w.origin < c.In || t+w.origin > end || (t+w.origin == end && phase == 0 && m.At != q.Duration()) {
						inside = false
						break
					}
					t = w.project(t)
				}
				if !inside {
					continue
				}
				if m.Branch != "" && slot == 0 {
					return fmt.Errorf("sequence: missing nested choice before %s%s", prefix, m.ID)
				}
				m.branchSlot = slot
				if m.Kind == "choice" {
					if slots >= MaxSubChoices {
						return fmt.Errorf("sequence exceeds %d nested choices", MaxSubChoices)
					}
					plan.answers[slots] = m.Choices
					slots++
					slot = uint8(slots)
					m.choiceSlot = slot
				}
				m.At = t
				m.ID = prefix + m.ID
				if m.Group != "" {
					if m.Scope != "iteration" {
						var key strings.Builder
						for _, part := range path {
							key.WriteString(part.clip.ID)
							key.WriteByte('/')
						}
						m.receipt = key.String() + m.Group
					}
					m.Group = prefix + m.Group
				}
			}
			if len(plan.markers) >= MaxEvents {
				return fmt.Errorf("sequence: expanded event limit exceeded")
			}
			plan.markers = append(plan.markers, m)
		}
		for i := range q.score.Tracks {
			t := &q.score.Tracks[i]
			if t.Muted {
				continue
			}
			work -= len(t.Clips)
			if work < 0 {
				return fmt.Errorf("sequence: expanded clip limit exceeded")
			}
			name := top
			if name == "" {
				name = t.ID
			}
			if t.Kind != "nested" {
				role := roles[t.Role]
				if role == "" {
					continue
				}
				if len(plan.lanes) >= MaxTracks*MaxDepth {
					return fmt.Errorf("sequence: expanded track limit exceeded")
				}
				plan.lanes = append(plan.lanes, boundLane{track: t, path: path, id: prefix + t.ID, top: name, role: role, priority: priority + t.Priority})
				for j := range t.Clips {
					c := &t.Clips[j]
					if c.Events != "" {
						if err := animations.expand(src, plan, hash, route, path, role, prefix, c); err != nil {
							return fmt.Errorf("sequence: animation %q: %w", c.ID, err)
						}
					}
					a, b := project(path, c.Window.Start), project(path, c.Window.End)
					if a < b {
						intervals = append(intervals, interval{channel{role, t.Property, priority + t.Priority}, a, b})
					}
				}
				continue
			}
			for j := range t.Clips {
				c := &t.Clips[j]
				child := sources[c.Asset]
				w := c.Window
				last, _, _ := w.boundary(w.End - 1)
				if w.Loop != 0 && w.Loop != child.Duration() || w.Loop == 0 && last >= child.Duration() {
					return fmt.Errorf("sequence clip %q exceeds the nested duration or needs an exact source loop", c.ID)
				}
				mapped, err := q.mapRoles(c, child, roles)
				if err != nil {
					return err
				}
				first, final := media.Tick(0), media.Tick(0)
				if w.Loop != 0 {
					// One output tick can cross several complete iterations after a speed edit.
					end, phase, _ := w.boundary(w.End)
					if phase == 0 && end > last {
						end--
					}
					first, final = w.In/w.Loop, end/w.Loop
				}
				if final-first >= MaxIterations {
					return fmt.Errorf("sequence clip %q exceeds loop budget", c.ID)
				}
				for k := first; ; k++ {
					label := prefix + c.ID + "/"
					if w.Loop != 0 {
						label += strconv.FormatInt(int64(k), 10) + "/"
					}
					sub := subWindow{c, k * w.Loop}
					if err := add(child, mapped, append(path[:len(path):len(path)], sub), label, name, priority+t.Priority); err != nil {
						return err
					}
					if k == final {
						break
					}
				}
			}
		}
		return nil
	}
	if err := add(p, roles, nil, "", "", 0); err != nil {
		return nil, err
	}
	slices.SortFunc(intervals, func(a, b interval) int {
		if d := strings.Compare(a.role, b.role); d != 0 {
			return d
		}
		if d := strings.Compare(a.property, b.property); d != 0 {
			return d
		}
		if d := cmp.Compare(a.priority, b.priority); d != 0 {
			return d
		}
		return cmp.Compare(a.start, b.start)
	})
	for i := 1; i < len(intervals); i++ {
		a, b := intervals[i-1], intervals[i]
		if a.channel == b.channel && a.end > b.start {
			return nil, fmt.Errorf("ambiguous nested priority for %s.%s", a.role, a.property)
		}
	}
	slices.SortFunc(plan.lanes, func(a, b boundLane) int {
		if d := strings.Compare(a.role, b.role); d != 0 {
			return d
		}
		if d := strings.Compare(a.track.Property, b.track.Property); d != 0 {
			return d
		}
		if d := cmp.Compare(b.priority, a.priority); d != 0 {
			return d
		}
		return strings.Compare(a.id, b.id)
	})
	// At one tick keep local commit groups intact, then process children in canonical track and source order.
	slices.SortStableFunc(plan.markers, func(a, b Marker) int { return cmp.Compare(a.At, b.At) })
	result := *p
	result.unlinked = false
	result.plan = plan
	copy(result.revision[:], hash.Sum(nil))
	// A child edit may move a marker outside its trim or across a parent operation.
	for _, m := range plan.markers {
		route.Write([]byte(m.ID))
		route.Write([]byte{0, m.choiceSlot, m.branchSlot})
	}
	copy(result.route[:], route.Sum(nil))
	return &result, nil
}
