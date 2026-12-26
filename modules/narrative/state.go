package narrative

import (
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"unsafe"

	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/rewind"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/modules/savegame/save"
	"go.akarpov.ru/aego/scene"
)

type saveSection struct{}

func (saveSection) Version() int { return 1 }
func (saveSection) Migrate(_ *aetext.Node, from, to int) error {
	return fmt.Errorf("dialogue: cannot migrate version %d to %d", from, to)
}
func (saveSection) LoadAbsent(w *engine.World) {
	if s := Of(w); s != nil {
		s.completeAll()
		s.silence()
		s.sessions = [4]session{}
		s.runs = 0
	}
}

func (s *Service) levelOf(h scene.NodeHandle) ids.NodeID {
	if levels, ok := engine.ServiceOf[persistence.LevelOwnership](s.world, "tiles.levels"); ok {
		return levels.LevelOwner(h)
	}
	return ids.NodeID{}
}

func (saveSection) Save(w *engine.World, out *save.Writer) error {
	s := Of(w)
	if s == nil {
		return errors.New("dialogue: missing service")
	}
	out.Int("runs", s.runs)
	out.Int("tokens", s.tokens)
	for i := range s.sessions {
		x := &s.sessions[i]
		if x.run == nil || x.pendingLevel.IsZero() && !s.sc.IsAlive(x.owner) {
			continue
		}
		b := out.Block("run", "")
		if !x.pendingLevel.IsZero() {
			b.Set("owner", aetext.NodeRef(x.pendingOwner.String()))
			b.String("level", x.pendingLevel.String())
		} else {
			ref, ok := b.RefValue(x.owner)
			if !ok {
				return fmt.Errorf("dialogue: owner of player %d cannot be saved", i)
			}
			b.Set("owner", ref)
			if ref.Kind == aetext.VNode {
				if level := s.levelOf(x.owner); !level.IsZero() {
					b.String("level", level.String())
				}
			}
		}
		b.Asset("graph", x.asset)
		rev := x.graph.Revision()
		b.String("revision", hex.EncodeToString(rev[:]))
		logic := x.graph.LogicRevision()
		b.String("logic", hex.EncodeToString(logic[:]))
		r := x.run.Snapshot()
		b.Int("run", r.Run)
		b.Int("step", r.Step)
		if x.lineTicks != 0 {
			b.Int("lineTicks", x.lineTicks)
		}
		b.Int("player", int64(i))
		b.String("entry", r.Entry)
		b.String("point", r.Node)
		b.String("phase", string(r.Phase))
		used := make([]aetext.Value, len(r.Used))
		for j, v := range r.Used {
			used[j] = aetext.String(v)
		}
		b.Set("used", aetext.List(used...))
		b.Set("cursor", r.Cursor())
	}
	return nil
}

func stateOf(b *save.Reader) (dialogue.State, error) {
	var st dialogue.State
	number := func(name string) int64 {
		v, _ := b.Value(name)
		if v.Kind != aetext.VInt {
			return -1
		}
		return v.Int
	}
	player := number("player")
	st.Run, st.Step = number("run"), number("step")
	st.Entry, st.Node = b.String("entry", ""), b.String("point", "")
	st.Phase = dialogue.Phase(b.String("phase", ""))
	if v, ok := b.Value("lineTicks"); ok && (v.Kind != aetext.VInt || v.Int < 0 || v.Int > maxLineTicks || st.Phase != dialogue.Line && st.Phase != dialogue.Choice) {
		return st, errors.New("invalid dialogue line clock")
	}
	v, _ := b.Value("used")
	if player < 0 || player >= 4 || st.Run <= 0 || st.Step <= 0 || st.Entry == "" || st.Node == "" || v.Kind != aetext.VList || len(v.List) > dialogue.MaxEdges {
		return st, errors.New("malformed dialogue cursor")
	}
	st.Player = int(player)
	cursor, _ := b.Value("cursor")
	if err := st.ReadCursor(cursor); err != nil {
		return st, fmt.Errorf("dialogue: invalid cursor: %w", err)
	}
	for i, item := range v.List {
		if item.Kind != aetext.VString || item.Str == "" || len(item.Str) > 96 || i > 0 && item.Str <= st.Used[i-1] {
			return st, errors.New("invalid consumed option")
		}
		st.Used = append(st.Used, item.Str)
	}
	return st, nil
}

func (saveSection) ValidateSaved(n *aetext.Node) error {
	if n == nil || len(n.Blocks) > 4 {
		return errors.New("dialogue: invalid player count")
	}
	runs, _ := n.Field("runs")
	if runs.Kind != aetext.VInt || runs.Int < 0 || runs.Int == math.MaxInt64 {
		return errors.New("dialogue: invalid run counter")
	}
	tokens, _ := n.Field("tokens")
	if tokens.Kind != aetext.VInt || tokens.Int < runs.Int || tokens.Int > math.MaxInt64-4 {
		return errors.New("dialogue: invalid presentation counter")
	}
	var players [4]bool
	seen := map[int64]bool{}
	for _, child := range n.Blocks {
		if child.Head != "run" || len(child.Blocks) != 0 {
			return errors.New("dialogue: expected a run")
		}
		b := save.NewReader(child, nil)
		st, err := stateOf(b)
		if err != nil {
			return err
		}
		if players[st.Player] || seen[st.Run] || st.Run > runs.Int {
			return errors.New("dialogue: duplicate or unissued run")
		}
		players[st.Player] = true
		seen[st.Run] = true
		owner, _ := b.Value("owner")
		rev := b.String("revision", "")
		if len(b.String("logic", "")) != 64 || len(rev) != 64 || b.Asset("graph").IsZero() || owner.Kind != aetext.VNode && owner.Kind != aetext.VStruct {
			return errors.New("dialogue: missing reference or revision")
		}
		if _, err := hex.DecodeString(b.String("logic", "")); err != nil {
			return errors.New("dialogue: invalid logic revision")
		}
		if _, err := hex.DecodeString(rev); err != nil {
			return err
		}
		if level, ok := b.Value("level"); ok {
			id, err := ids.ParseNodeID(level.Str)
			if level.Kind != aetext.VString || err != nil || id.IsZero() || owner.Kind != aetext.VNode {
				return errors.New("dialogue: invalid level for owner")
			}
		}
		if owner.Kind == aetext.VNode {
			id, e := ids.ParseNodeID(owner.Str)
			if e != nil || id.IsZero() {
				return errors.New("dialogue: invalid owner ID")
			}
		}
	}
	return nil
}

func (s *Service) prepare(in *save.Reader, resolve bool, facts dialogue.Facts) ([4]session, error) {
	var next [4]session
	if s == nil || s.sc == nil || s.tokens > math.MaxInt64-4 {
		return next, dialogue.ErrStale
	}
	for _, b := range in.Blocks("run") {
		st, err := stateOf(b)
		if err != nil {
			return next, err
		}
		x := &next[st.Player]
		x.asset = b.Asset("graph")
		x.lineTicks = b.Int("lineTicks", 0)
		x.graph, err = s.load(x.asset)
		if err != nil {
			return next, err
		}
		rev := x.graph.LogicRevision()
		if hex.EncodeToString(rev[:]) != b.String("logic", "") {
			return next, fmt.Errorf("dialogue %s has changed, migrate the save before loading", x.asset.String())
		}
		x.token = max(s.tokens, in.Int("tokens", 0)) + int64(st.Player) + 1
		x.run, err = x.graph.RestoreWith(st, x.token, facts)
		if err != nil {
			return next, err
		}
		if resolve {
			h, ok := b.Ref("owner")
			level, _ := ids.ParseNodeID(b.String("level", ""))
			if !level.IsZero() && !ok && s.sc.Handle(level).IsZero() {
				ref, _ := b.Value("owner")
				x.pendingOwner, _ = ids.ParseNodeID(ref.Str)
				x.pendingLevel = level
				x.notify = !x.run.Done()
				continue
			}
			if !ok || !s.sc.IsAlive(h) || !level.IsZero() && s.levelOf(h) != level {
				return next, fmt.Errorf("dialogue: missing owner for player %d", st.Player)
			}
			x.owner = h
			if !x.run.Done() {
				if err := s.checkView(h, x.graph, st.Player); err != nil {
					return next, err
				}
			}
		}
		x.notify = !x.run.Done()
	}
	return next, nil
}

type savedFacts struct{ aetext.Node }

func (f *savedFacts) Global(key string) (aetext.Value, bool) { return f.Field(key) }
func (*savedFacts) ApplyFacts([]aetext.Field) error {
	return errors.New("dialogue: save validation is read-only")
}

func (saveSection) CheckResources(w *engine.World, n *aetext.Node, globals []aetext.Field) error {
	_, err := Of(w).prepare(save.NewReader(n, nil), false, &savedFacts{aetext.Node{Fields: globals}})
	return err
}

func (sec saveSection) Load(w *engine.World, in *save.Reader) error {
	if err := sec.ValidateSaved(in.Node()); err != nil {
		return err
	}
	s := Of(w)
	next, err := s.prepare(in, true, s.facts())
	if err != nil {
		return err
	}
	s.completeAll()
	s.sessions = next
	s.restored()
	s.runs = in.Int("runs", 0)
	s.tokens = max(s.tokens, in.Int("tokens", 0)) + 4
	return nil
}

// Rewind retains immutable graph revisions and copies only the cursors.
type checkpoint struct {
	runs, tokens int64
	sessions     [4]session
	director     director
	bytes        int
}

func (k *checkpoint) Size() int { return k.bytes }
func (s *Service) Capture(reuse rewind.Key) rewind.Key {
	k, _ := reuse.(*checkpoint)
	if k == nil {
		k = new(checkpoint)
	}
	*k = checkpoint{runs: s.runs, tokens: s.tokens, sessions: s.sessions, bytes: int(unsafe.Sizeof(*k))}
	d, extra := s.director.fork()
	k.director = d
	k.bytes += extra
	for i := range k.sessions {
		x := &k.sessions[i]
		if x.run == nil {
			continue
		}
		x.run = x.run.Fork()
		k.bytes += x.run.Size()
	}
	return k
}

func (s *Service) Restore(key rewind.Key) {
	k := key.(*checkpoint)
	s.resetPresentation()
	s.director, _ = k.director.fork()
	s.runs, s.tokens, s.sessions = k.runs, k.tokens, k.sessions
	s.restored()
	for i := range s.sessions {
		x := &s.sessions[i]
		if x.run != nil {
			x.run = x.run.Fork()
		}
	}
}

func (s *Service) Hash(h *rewind.Hasher) {
	s.hashDirector(h)
	h.I64(s.runs)
	h.I64(s.tokens)
	for i := range s.sessions {
		x := &s.sessions[i]
		h.Bool(x.run != nil)
		if x.run == nil {
			continue
		}
		owner := s.sc.ID(x.owner)
		if !x.pendingLevel.IsZero() {
			owner = x.pendingOwner
			h.U64(x.pendingLevel.Hi)
			h.U64(x.pendingLevel.Lo)
			h.Int(x.pendingTicks)
		}
		h.U64(owner.Hi)
		h.U64(owner.Lo)
		h.U64(x.asset.Hi)
		h.U64(x.asset.Lo)
		rev := x.graph.Revision()
		h.Bytes(rev[:])
		h.I64(x.token)
		h.U64(x.completion)
		if x.run.Phase() == dialogue.Command && !x.notify {
			h.U64(x.dispatchedBy)
		}
		h.I64(x.lineTicks)
		h.Bool(x.notify)
		st := x.run.Snapshot()
		h.I64(st.Run)
		h.I64(st.Step)
		h.Int(st.Player)
		h.String(st.Entry)
		h.String(st.Node)
		h.String(string(st.Phase))
		h.Bytes(aetext.Write(&aetext.Node{Head: "cursor", Fields: st.Cursor().Obj}))
		for j := 0; j < x.run.Count(); j++ {
			o, _ := x.run.Offer(j)
			h.String(o.ID)
			h.Bool(o.Enabled)
		}
		h.Int(len(st.Used))
		for _, v := range st.Used {
			h.String(v)
		}
	}
}
