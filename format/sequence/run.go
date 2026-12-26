package sequence

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/core/ids"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/format/aetext"
)

type Facts interface {
	Global(string) (aetext.Value, bool)
	ApplyFacts([]aetext.Field) error
}

// Identity belongs to the restored save branch. Retry, locale and device changes retain it.
type Identity struct {
	Story, Quest, Attempt, Run string
}

type Phase string

const (
	Playing   Phase = "play"
	Choosing  Phase = "choice"
	Waiting   Phase = "request"
	Failed    Phase = "failed"
	Completed Phase = "completed"
	Cancelled Phase = "cancelled"
)

var (
	ErrStale  = errors.New("sequence: stale or foreign confirmation")
	ErrAnswer = errors.New("sequence: unknown answer")
	ErrState  = errors.New("sequence: inconsistent saved cursor or revision")
)

// Up to 64 independently branching nested activations can contribute choices to one playhead.
const MaxSubChoices = 64

type State struct {
	Answers         [MaxSubChoices]uint8
	Version         int
	Revision        [32]byte
	Identity        Identity
	Phase           Phase
	Cursor          media.Tick
	Iteration, Next int
	Branch          string
	Skip            bool
	Tries           uint32
}

type Run struct {
	p          *Program
	facts      Facts
	state      State
	generation uint64
}

// Ticket is valid only in the issuing world. Key survives restore and retry at an external barrier.
type Ticket struct {
	Key        string
	Generation uint64
	Try        uint32
}

type Barrier struct {
	Dialogue         ids.AssetID
	Ticket           Ticket
	ID, Kind, Target string
	Value            aetext.Value
	Choices          []string
}

type Signal struct {
	Actor        string
	Presentation bool
	ID, Target   string
	Value        aetext.Value
	Iteration    int
	At           media.Tick
}

type Result struct {
	Signals   []Signal
	Finished  bool
	More      bool
	Remaining media.Tick
}

func (id Identity) valid() bool {
	return valid(id.Story) && valid(id.Quest) && valid(id.Attempt) && valid(id.Run)
}

func (p *Program) New(id Identity, generation uint64, facts Facts) (*Run, error) {
	if p.unlinked || !id.valid() || generation == 0 || facts == nil {
		return nil, ErrState
	}
	return &Run{p: p, facts: facts, state: State{Version: Version, Revision: p.revision, Identity: id, Phase: Playing}, generation: generation}, nil
}

func (r *Run) Snapshot() State { return r.state }

// Bookmark stores stable marker and answer IDs. Ordinals only exist in the live run.
type Bookmark struct {
	Marker  string
	Answers []SavedAnswer
	Address [32]byte
}

type SavedAnswer struct{ Marker, Answer string }

func (p *Program) address(s State, b Bookmark) [32]byte {
	key := binary.LittleEndian.AppendUint64(nil, uint64(s.Cursor))
	key = append(key, s.Revision[:]...)
	key = append(key, p.route[:]...)
	for _, part := range []string{string(s.Phase), s.Branch, b.Marker} {
		key = append(key, part...)
		key = append(key, 0)
	}
	for _, answer := range b.Answers {
		key = append(key, answer.Marker...)
		key = append(key, 0)
		key = append(key, answer.Answer...)
		key = append(key, 0)
	}
	return sha256.Sum256(key)
}

func (r *Run) Bookmark() Bookmark {
	var b Bookmark
	events, s := r.p.events(), r.state
	if s.Next < len(events) {
		b.Marker = events[s.Next].ID
	}
	if s.Answers != [MaxSubChoices]uint8{} {
		for _, m := range events[:s.Next] {
			if m.choiceSlot == 0 {
				continue
			}
			if n := s.Answers[m.choiceSlot-1]; n != 0 {
				b.Answers = append(b.Answers, SavedAnswer{m.ID, m.Choices[n-1]})
			}
		}
	}
	b.Address = r.p.address(s, b)
	return b
}

// RebaseSaved uses marker identity within an unchanged operation order. Restore checks the resulting cursor.
func (p *Program) RebaseSaved(s State, b Bookmark) (State, error) {
	events := p.events()
	if len(b.Answers) > MaxSubChoices || s.Cursor < 0 || s.Cursor > p.Duration() || p.address(s, b) != b.Address {
		return State{}, ErrState
	}
	s.Next = len(events)
	s.Answers = [MaxSubChoices]uint8{}
	answers := b.Answers
	for i, m := range events {
		if m.ID == b.Marker {
			s.Next = i
			break
		}
		if m.choiceSlot != 0 && len(answers) > 0 && answers[0].Marker == m.ID {
			n := slices.Index(m.Choices, answers[0].Answer)
			if n < 0 {
				return State{}, ErrState
			}
			s.Answers[m.choiceSlot-1] = uint8(n + 1)
			answers = answers[1:]
		}
	}
	if len(answers) > 0 || b.Marker != "" && s.Next == len(events) {
		return State{}, ErrState
	}
	if s.Revision != p.revision {
		lo, hi := media.Tick(0), p.Duration()
		if s.Next > 0 {
			lo = events[s.Next-1].At
		}
		if s.Next < len(events) {
			hi = events[s.Next].At
		}
		switch s.Phase {
		case Waiting, Failed, Choosing:
			s.Cursor = hi
		default:
			s.Cursor = min(hi, max(lo, s.Cursor))
		}
		s.Revision = p.revision
	}
	return s, nil
}

func (p *Program) Restore(s State, generation uint64, facts Facts) (*Run, error) {
	events := p.events()
	if s.Version != Version || s.Revision != p.revision || s.Cursor < 0 || s.Cursor > p.Duration() || s.Iteration < 0 || s.Iteration >= p.score.Iterations || s.Next < 0 || s.Next > len(events) {
		return nil, ErrState
	}
	if s.Next > 0 && events[s.Next-1].At > s.Cursor {
		return nil, ErrState
	}
	if s.Next < len(events) {
		m := events[s.Next]
		if m.At < s.Cursor || m.Group != "" && s.Next > 0 && events[s.Next-1].Group == m.Group {
			return nil, ErrState
		}
	}
	var options [MaxSubChoices]bool
	for _, m := range events[:s.Next] {
		if m.choiceSlot != 0 && m.Kind == "choice" && int(s.Answers[m.choiceSlot-1]) <= len(m.Choices) {
			options[m.choiceSlot-1] = true
		}
	}
	for i, b := range s.Answers {
		if b != 0 && !options[i] {
			return nil, ErrState
		}
	}
	if s.Branch != "" {
		found := false
		for _, m := range events[:s.Next] {
			if m.choiceSlot == 0 && m.Kind == "choice" && slices.Contains(m.Choices, s.Branch) {
				found = true
				break
			}
		}
		if !found {
			return nil, ErrState
		}
	}
	if (s.Phase == Cancelled || s.Phase == Completed) && s.Skip {
		return nil, ErrState
	}
	if s.Phase != Waiting && s.Phase != Failed && s.Tries != 0 {
		return nil, ErrState
	}
	switch s.Phase {
	case Playing, Cancelled:
	case Completed:
		if s.Cursor != p.Duration() || s.Next != len(events) || s.Iteration+1 != p.score.Iterations {
			return nil, ErrState
		}
	case Waiting, Failed, Choosing:
		if s.Next == len(events) {
			return nil, ErrState
		}
		m := events[s.Next]
		if m.At != s.Cursor || !p.matches(m, &s) {
			return nil, ErrState
		}
		if s.Phase == Choosing {
			if m.Kind != "choice" || s.Skip {
				return nil, ErrState
			}
		} else if m.Kind != "request" || s.Tries == 0 {
			return nil, ErrState
		}
	default:
		return nil, ErrState
	}
	r, err := p.New(s.Identity, generation, facts)
	if err != nil {
		return nil, err
	}
	r.state = s
	return r, nil
}

func (r *Run) key(scope, name string) string {
	s := r.state
	id := s.Identity
	parts := []string{id.Story, id.Quest, scope, name}
	if scope != "world" {
		parts = append(parts, id.Attempt)
	}
	if scope == "run" || scope == "iteration" || scope == "barrier" {
		parts = append(parts, id.Run)
	}
	if scope == "iteration" || scope == "barrier" {
		parts = append(parts, strconv.Itoa(s.Iteration))
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "/")))
	return receiptPrefix + hex.EncodeToString(sum[:])
}

// Progress reports the current branch without replaying actions or exposing request tickets.
type Progress struct {
	Next, Target, LastGroup string
	At                      media.Tick
	Applied, Truncated      bool
}

func (r *Run) Progress() Progress {
	var info Progress
	events, s := r.p.events(), &r.state
	// Avoid scanning a whole marker sheet when the profiler is open.
	const limit = 256
	for i := s.Next; i < len(events); i++ {
		if i-s.Next >= limit {
			info.Truncated = true
			break
		}
		m := events[i]
		if (m.Kind == "choice" || m.Kind == "request") && r.p.matches(m, s) {
			info.Next, info.At, info.Target = m.ID, m.At, m.Target
			break
		}
	}
	for i := s.Next - 1; i >= 0; i-- {
		if s.Next-i > limit {
			info.Truncated = true
			break
		}
		m := events[i]
		if m.Group == "" || !r.p.matches(m, s) {
			continue
		}
		name := m.receipt
		if name == "" {
			name = m.Group
		}
		info.LastGroup = m.Group
		if r.facts != nil {
			v, ok := r.facts.Global(r.key(m.Scope, name))
			info.Applied = ok && v.Kind == aetext.VBool && v.Bool
		}
		break
	}
	return info
}

func (r *Run) Pending() (Barrier, bool) {
	switch r.state.Phase {
	case Waiting, Failed, Choosing:
	default:
		return Barrier{}, false
	}
	m := r.p.events()[r.state.Next]
	return Barrier{Dialogue: m.Dialogue, Ticket: Ticket{Key: r.key("barrier", m.ID), Generation: r.generation, Try: r.state.Tries}, ID: m.ID, Kind: m.Kind, Target: m.Target, Value: m.Value, Choices: slices.Clone(m.Choices)}, true
}

func (r *Run) Choose(t Ticket, answer string) error {
	b, ok := r.Pending()
	if !ok || r.state.Phase != Choosing || b.Ticket != t {
		return ErrStale
	}
	if !slices.Contains(b.Choices, answer) {
		return ErrAnswer
	}
	m := r.p.events()[r.state.Next]
	if !allows(r.facts, nil, m) {
		return ErrStale
	}
	if m.choiceSlot == 0 {
		r.state.Branch = answer
	} else {
		r.state.Answers[m.choiceSlot-1] = uint8(slices.Index(b.Choices, answer) + 1)
	}
	r.state.Next++
	r.state.Phase = Playing
	return nil
}

func (r *Run) Confirm(t Ticket, success bool) error {
	b, ok := r.Pending()
	if !ok || r.state.Phase != Waiting || b.Ticket != t {
		return ErrStale
	}
	if !success {
		r.state.Phase = Failed
		return nil
	}
	r.state.Next++
	r.state.Tries = 0
	r.state.Phase = Playing
	return nil
}

func (r *Run) Retry(t Ticket) error {
	b, ok := r.Pending()
	if !ok || r.state.Phase != Failed || b.Ticket != t || t.Try == math.MaxUint32 {
		return ErrStale
	}
	r.state.Tries++
	r.state.Phase = Waiting
	return nil
}

func (r *Run) Cancel() bool {
	if r.state.Phase == Completed || r.state.Phase == Cancelled {
		return false
	}
	r.state.Phase = Cancelled
	r.state.Tries = 0
	r.state.Skip = false
	return true
}

func read(f Facts, draft []aetext.Field, name string) (aetext.Value, bool) {
	for i := len(draft) - 1; i >= 0; i-- {
		if draft[i].Name == name {
			return draft[i].Value, true
		}
	}
	return f.Global(name)
}

func allows(f Facts, draft []aetext.Field, m Marker) bool {
	if m.When == "" {
		return true
	}
	v, ok := read(f, draft, m.When)
	if !ok || v.Kind != m.Equals.Kind {
		return false
	}
	switch v.Kind {
	case aetext.VInt:
		return v.Int == m.Equals.Int
	case aetext.VBool:
		return v.Bool == m.Equals.Bool
	case aetext.VFloat:
		return v.Float == m.Equals.Float
	case aetext.VString:
		return v.Str == m.Equals.Str
	}
	return false
}

func (r *Run) commit(events []Marker) error {
	first := events[0]
	group := first.Group
	if first.receipt != "" {
		group = first.receipt
	}
	key := r.key(first.Scope, group)
	if v, ok := r.facts.Global(key); ok {
		if v.Kind != aetext.VBool || !v.Bool {
			return fmt.Errorf("sequence: corrupt receipt for %s", first.Group)
		}
		return nil
	}
	draft := make([]aetext.Field, 0, len(events)+1)
	for _, m := range events {
		if !allows(r.facts, draft, m) {
			continue
		}
		prev, exists := read(r.facts, draft, m.Target)
		v := m.Value
		if exists && prev.Kind != v.Kind {
			return fmt.Errorf("sequence: type mismatch at %s", m.ID)
		}
		if m.Kind == "add" {
			if !exists {
				return fmt.Errorf("sequence: missing integer %q", m.Target)
			}
			if v.Int > 0 && prev.Int > math.MaxInt64-v.Int || v.Int < 0 && prev.Int < math.MinInt64-v.Int {
				return fmt.Errorf("sequence: integer overflow at %s", m.ID)
			}
			v.Int += prev.Int
		}
		draft = append(draft, aetext.Field{Name: m.Target, Value: v})
	}
	if len(draft) == 0 {
		return nil
	}
	return r.facts.ApplyFacts(append(draft, aetext.Field{Name: key, Value: aetext.Bool(true)}))
}

// PendingTick reports an event or loop boundary that only simulation may consume.
func (r *Run) PendingTick() bool {
	return r.state.Phase == Playing && r.state.Cursor == r.nextBoundary()
}

func (r *Run) nextBoundary() media.Tick {
	if events := r.p.events(); r.state.Next < len(events) {
		return events[r.state.Next].At
	}
	return r.p.Duration()
}

// AdvanceDisplay moves to the next boundary at most. The caller may submit the remainder at a permitted tick.
func (r *Run) AdvanceDisplay(delta media.Tick) media.Tick {
	if delta <= 0 || r.state.Phase != Playing || r.state.Skip {
		return 0
	}
	step := min(delta, r.nextBoundary()-r.state.Cursor)
	r.state.Cursor += step
	return delta - step
}

// Advance starts at zero. A barrier discards the unspent step, so waiting never causes catch-up.
func (r *Run) Advance(delta media.Tick) (Result, error) {
	if delta < 0 {
		return Result{}, errors.New("sequence: restore a checkpoint to move backwards")
	}
	return r.walk(delta)
}

func (r *Run) Skip() (Result, error) {
	if r.state.Phase == Playing {
		r.state.Skip = true
	}
	return r.walk(0)
}

func (r *Run) walk(delta media.Tick) (Result, error) {
	s := &r.state
	var out Result
	if s.Phase != Playing {
		return out, nil
	}
	events := r.p.events()
	duration := r.p.Duration()
	const maxCrossings = 512
	work := 0
	for {
		from := s.Cursor
		step := min(delta, duration-s.Cursor)
		if s.Skip {
			step = duration - s.Cursor
		}
		target := s.Cursor + step
		for s.Next < len(events) && events[s.Next].At <= target {
			if work >= maxCrossings {
				out.More = true
				if !s.Skip {
					out.Remaining = delta - (s.Cursor - from)
				}
				return out, nil
			}
			m := events[s.Next]
			s.Cursor = m.At
			end := s.Next + 1
			if m.Group != "" {
				for end < len(events) && events[end].Group == m.Group {
					end++
				}
			}
			if r.p.matches(m, s) {
				if m.Group != "" {
					if err := r.commit(events[s.Next:end]); err != nil {
						return out, err
					}
				} else if allows(r.facts, nil, m) {
					switch m.Kind {
					case "choice":
						s.Skip = false
						s.Phase = Choosing
						return out, nil
					case "request":
						s.Tries = 1
						s.Phase = Waiting
						return out, nil
					case "signal":
						if !s.Skip {
							out.Signals = append(out.Signals, Signal{ID: m.ID, Actor: m.actor, Presentation: m.presentation, Target: m.Target, Value: m.Value, Iteration: s.Iteration, At: m.At})
						}
					}
				}
			}
			work += end - s.Next
			s.Next = end
		}
		s.Cursor = target
		if s.Cursor != duration {
			return out, nil
		}
		if s.Iteration+1 == r.p.score.Iterations {
			s.Phase = Completed
			s.Skip = false
			out.Finished = true
			return out, nil
		}
		if !s.Skip {
			delta -= step
		}
		s.Iteration++
		s.Next = 0
		s.Cursor = 0
		s.Branch = ""
		s.Answers = [MaxSubChoices]uint8{}
	}
}

func (r *Run) Fork() *Run {
	clone := *r
	return &clone
}
