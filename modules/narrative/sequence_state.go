package narrative

import (
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strconv"
	"unsafe"

	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/core/rewind"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/sequence"
	"go.akarpov.ru/aego/modules/savegame/save"
	"go.akarpov.ru/aego/scene"
)

type sequenceSection struct{}

func (sequenceSection) Version() int { return 2 }
func (sequenceSection) Migrate(n *aetext.Node, from, to int) error {
	if from != 1 || to != 2 || n == nil || len(n.Blocks) > sequenceSlots {
		return fmt.Errorf("sequence: cannot migrate version %d to %d", from, to)
	}
	for _, child := range n.Blocks {
		child.SetField("legacy", aetext.Bool(true))
	}
	return nil
}
func (sequenceSection) LoadAbsent(w *engine.World) {
	if s := Of(w); s != nil {
		s.resetPresentation()
		s.director = director{token: s.director.token}
	}
}

func (sequenceSection) Save(w *engine.World, out *save.Writer) error {
	s := Of(w)
	if s == nil {
		return errors.New("sequence: missing service")
	}
	d := &s.director
	out.Int("last", d.last)
	out.Int("tokens", d.token)
	for i := range d.slots {
		x := &d.slots[i]
		if x.run == nil || !s.sc.IsAlive(x.owner) {
			continue
		}
		b := out.Block("run", "")
		if !b.Ref("owner", x.owner) {
			return fmt.Errorf("sequence: cannot save owner %d", x.id)
		}
		b.Int("slot", int64(i))
		b.Asset("timeline", x.asset)
		b.Int("run", x.id)
		st := x.run.Snapshot()
		b.String("revision", hex.EncodeToString(st.Revision[:]))
		pos := x.run.Bookmark()
		b.String("marker", pos.Marker)
		b.String("address", hex.EncodeToString(pos.Address[:]))
		for _, decision := range pos.Answers {
			b.Block("answer", decision.Marker).String("option", decision.Answer)
		}
		b.Int("version", int64(st.Version))
		b.String("quest", st.Identity.Quest)
		b.String("attempt", st.Identity.Attempt)
		b.String("phase", string(st.Phase))
		if x.dialogueRun != 0 {
			b.Int("dialogueRun", x.dialogueRun)
		}
		b.String("branch", st.Branch)
		b.Int("cursor", int64(st.Cursor))
		b.Int("iteration", int64(st.Iteration))
		b.Int("tries", int64(st.Tries))
		b.Bool("skipping", st.Skip)
		b.Bool("skip", x.skip)
		b.Bool("stop", x.stop)
		b.Bool("paused", x.paused)
		b.Bool("prepared", x.prepared)
		b.Int("fractionBits", int64(math.Float64bits(x.fraction)))
		b.Int("debt", int64(x.debt))
		b.String("error", x.fault)
		if x.active() {
			for _, r := range x.roles {
				if !s.sc.IsAlive(r.Target) && x.score.OptionalRole(r.Role) {
					continue
				}
				if !b.Block("binding", r.Role).Ref("target", r.Target) {
					return fmt.Errorf("sequence: cannot save role %s", r.Role)
				}
			}
		}
	}
	return nil
}

func requiredInt(b *save.Reader, k string) int64 {
	if v, ok := b.Value(k); ok && v.Kind == aetext.VInt {
		return v.Int
	}
	return -1
}

func cursor(b *save.Reader) (sequence.State, error) {
	var st sequence.State
	rev := b.String("revision", "")
	if len(rev) != 64 {
		return st, sequence.ErrState
	}
	if _, err := hex.Decode(st.Revision[:], []byte(rev)); err != nil {
		return st, err
	}
	st.Identity = sequence.Identity{Story: b.Asset("timeline").String(), Quest: b.String("quest", ""), Attempt: b.String("attempt", ""), Run: strconv.FormatInt(requiredInt(b, "run"), 10)}
	st.Cursor = media.Tick(requiredInt(b, "cursor"))
	st.Phase = sequence.Phase(b.String("phase", ""))
	st.Branch = b.String("branch", "")
	if v, ok := b.Value("answers"); ok {
		if v.Kind != aetext.VString || len(v.Str) != len(st.Answers)*2 {
			return st, sequence.ErrState
		}
		if _, err := hex.Decode(st.Answers[:], []byte(v.Str)); err != nil {
			return st, sequence.ErrState
		}
	}
	st.Skip = b.Bool("skipping", false)
	iteration, tries := requiredInt(b, "iteration"), requiredInt(b, "tries")
	var next int64
	if b.Bool("legacy", false) {
		if b.Has("marker") || b.Has("address") {
			return st, sequence.ErrState
		}
		next = requiredInt(b, "next")
	} else {
		marker, ok := b.Value("marker")
		if !ok || marker.Kind != aetext.VString || len(marker.Str) > 1024 || len(b.String("address", "")) != 64 || b.Has("next") || b.Has("answers") {
			return st, sequence.ErrState
		}
	}
	if requiredInt(b, "version") != sequence.Version || iteration < 0 || iteration >= sequence.MaxIterations || next < 0 || next > sequence.MaxEvents || tries < 0 || tries > math.MaxUint32 || st.Cursor < 0 || len(st.Branch) > 96 || len(st.Identity.Quest) > 96 || len(st.Identity.Attempt) > 96 {
		return st, sequence.ErrState
	}
	st.Version, st.Iteration, st.Next, st.Tries = sequence.Version, int(iteration), int(next), uint32(tries)
	return st, nil
}

func hasReference(b *save.Reader, k string) bool {
	v, ok := b.Value(k)
	return ok && (v.Kind == aetext.VNode || v.Kind == aetext.VStruct)
}

func (sequenceSection) ValidateSaved(n *aetext.Node) error {
	if n == nil || len(n.Blocks) > sequenceSlots {
		return sequence.ErrState
	}
	r := save.NewReader(n, nil)
	last, tokens := requiredInt(r, "last"), requiredInt(r, "tokens")
	if last < 0 || last == math.MaxInt64 || tokens < 0 || tokens > math.MaxInt64-sequenceSlots {
		return sequence.ErrState
	}
	var used [sequenceSlots]bool
	ids := map[int64]bool{}
	for _, child := range n.Blocks {
		if child.Head != "run" || len(child.Blocks) > sequence.MaxRoles+sequence.MaxSubChoices {
			return sequence.ErrState
		}
		b := save.NewReader(child, nil)
		slot, id := requiredInt(b, "slot"), requiredInt(b, "run")
		if slot < 0 || slot >= sequenceSlots || used[slot] || id <= 0 || id > last || ids[id] || b.Asset("timeline").IsZero() || !hasReference(b, "owner") {
			return sequence.ErrState
		}
		used[slot], ids[id] = true, true
		st, err := cursor(b)
		if err != nil {
			return err
		}
		for _, k := range []string{"skip", "stop", "skipping", "prepared", "paused"} {
			if v, _ := b.Value(k); v.Kind != aetext.VBool {
				return sequence.ErrState
			}
		}
		for _, k := range []string{"error", "branch", "quest", "attempt"} {
			if v, _ := b.Value(k); v.Kind != aetext.VString {
				return sequence.ErrState
			}
		}
		bits, _ := b.Value("fractionBits")
		frac := math.Float64frombits(uint64(bits.Int))
		debt := requiredInt(b, "debt")
		fault := b.String("error", "")
		if bits.Kind != aetext.VInt || math.IsNaN(frac) || math.Abs(frac) > .5 || debt < 0 || debt > int64(media.Second) || len(fault) > 4096 {
			return sequence.ErrState
		}
		if b.Bool("prepared", false) && (st.Cursor != 0 || st.Iteration != 0 || st.Next != 0 || st.Branch != "" || st.Skip || frac != 0 || debt != 0 || fault != "" || b.Bool("skip", false) || b.Bool("paused", false)) {
			return sequence.ErrState
		}
		if st.Phase != sequence.Playing && (debt != 0 || fault != "" || b.Bool("skip", false) || b.Bool("paused", false) || b.Bool("prepared", false)) {
			return sequence.ErrState
		}
		if ref, ok := b.Value("dialogueRun"); ok && (ref.Kind != aetext.VInt || ref.Int <= 0 || st.Phase != sequence.Waiting) {
			return sequence.ErrState
		}
		ended := st.Phase == sequence.Completed || st.Phase == sequence.Cancelled
		if ended && b.Bool("stop", false) {
			return sequence.ErrState
		}
		names := map[string]bool{}
		answers := 0
		for _, ref := range child.Blocks {
			if ref.Head == "answer" {
				answers++
				option, _ := ref.Field("option")
				if b.Bool("legacy", false) || b.Bool("prepared", false) || answers > sequence.MaxSubChoices || len(ref.Blocks) > 0 || len(ref.Fields) != 1 || ref.Label == "" || len(ref.Label) > 1024 || option.Kind != aetext.VString || option.Str == "" || len(option.Str) > 96 {
					return sequence.ErrState
				}
				continue
			}
			if ended || len(names) >= sequence.MaxRoles || ref.Head != "binding" || len(ref.Blocks) != 0 || ref.Label == "" || len(ref.Label) > 96 || names[ref.Label] || !hasReference(save.NewReader(ref, nil), "target") {
				return sequence.ErrState
			}
			names[ref.Label] = true
		}
	}
	return nil
}

// Build every slot before replacing the live director. Outstanding barriers get fresh delivery tokens.
func (s *Service) readDirector(in *save.Reader, resolve bool, facts sequence.Facts) (director, error) {
	var d director
	if s == nil || s.sc == nil || in == nil {
		return d, sequence.ErrState
	}
	if err := (sequenceSection{}).ValidateSaved(in.Node()); err != nil {
		return d, err
	}
	d.last = in.Int("last", 0)
	d.token = max(s.director.token, in.Int("tokens", 0))
	if d.token > math.MaxInt64-sequenceSlots {
		return d, sequence.ErrState
	}
	owners := map[scene.NodeHandle]bool{}
	for _, b := range in.Blocks("run") {
		st, err := cursor(b)
		if err != nil {
			return d, err
		}
		x := &d.slots[b.Int("slot", -1)]
		x.id, x.asset = b.Int("run", 0), b.Asset("timeline")
		x.score, err = s.score(x.asset)
		if err != nil {
			return d, err
		}
		if !b.Bool("legacy", false) {
			pos := sequence.Bookmark{Marker: b.String("marker", "")}
			if _, err = hex.Decode(pos.Address[:], []byte(b.String("address", ""))); err != nil {
				return d, sequence.ErrState
			}
			for _, answer := range b.Blocks("answer") {
				pos.Answers = append(pos.Answers, sequence.SavedAnswer{Marker: answer.Label(), Answer: answer.String("option", "")})
			}
			st, err = x.score.RebaseSaved(st, pos)
			if err != nil || b.Bool("prepared", false) && st.Next != 0 {
				return d, fmt.Errorf("sequence %s run %d at %q: %w", x.asset.String(), x.id, pos.Marker, sequence.ErrState)
			}
		}
		x.run, err = x.score.Restore(st, uint64(s.world.ID()), facts)
		if err != nil {
			return d, fmt.Errorf("sequence %s run %d: %w", x.asset.String(), x.id, err)
		}
		x.fraction = math.Float64frombits(uint64(b.Int("fractionBits", 0)))
		x.dialogueRun = b.Int("dialogueRun", 0)
		if x.dialogueRun != 0 {
			if barrier, ok := x.run.Pending(); !ok || barrier.Dialogue.IsZero() {
				return d, sequence.ErrState
			}
		}
		x.debt = media.Tick(b.Int("debt", 0))
		x.skip, x.stop = b.Bool("skip", false), b.Bool("stop", false)
		x.fault = b.String("error", "")
		x.paused, x.prepared = b.Bool("paused", false), b.Bool("prepared", false)
		if !resolve {
			continue
		}
		owner, ok := b.Ref("owner")
		if !ok || !s.sc.IsAlive(owner) {
			return d, fmt.Errorf("sequence: missing owner of run %d", x.id)
		}
		x.owner = owner
		if !x.active() {
			continue
		}
		if owners[owner] {
			return d, errors.New("sequence: duplicate active owner")
		}
		owners[owner] = true
		var bindings []Binding
		for _, r := range b.Blocks("binding") {
			h, ok := r.Ref("target")
			if !ok && !x.score.OptionalRole(r.Label()) {
				return d, fmt.Errorf("sequence: missing target for %s", r.Label())
			}
			bindings = append(bindings, Binding{Role: r.Label(), Target: h})
		}
		if x.prepared {
			roles := x.score.Roles()
			for _, v := range bindings {
				valid := false
				for _, r := range roles {
					if r.ID == v.Role && s.matches(v.Target, r.Kind) {
						valid = true
						break
					}
				}
				if !valid {
					return d, sequence.ErrState
				}
			}
			x.roles = bindings
			continue
		}
		x.roles, err = s.bindRoles(x.score, bindings)
		if err != nil {
			return d, err
		}
	}
	return d, nil
}

func (sequenceSection) CheckResources(w *engine.World, n *aetext.Node, globals []aetext.Field) error {
	_, err := Of(w).readDirector(save.NewReader(n, nil), false, &savedFacts{aetext.Node{Fields: globals}})
	return err
}
func (sequenceSection) Load(w *engine.World, in *save.Reader) error {
	s := Of(w)
	d, err := s.readDirector(in, true, s.facts())
	if err != nil {
		return err
	}
	s.resetPresentation()
	s.director = d
	return nil
}

func (d director) fork() (director, int) {
	n := 0
	for i := range d.slots {
		x := &d.slots[i]
		if x.run != nil {
			x.run = x.run.Fork()
			n += int(unsafe.Sizeof(*x.run)) + len(x.roles)*int(unsafe.Sizeof(Binding{})) + len(x.fault)
		}
	}
	return d, n
}

func (s *Service) hashDirector(h *rewind.Hasher) {
	d := &s.director
	h.I64(d.last)
	h.I64(d.token)
	for i := range d.slots {
		x := &d.slots[i]
		h.Bool(x.run != nil)
		if x.run == nil {
			continue
		}
		owner := s.sc.ID(x.owner)
		h.U64(owner.Hi)
		h.U64(owner.Lo)
		st := x.run.Snapshot()
		h.Int(st.Version)
		h.Bytes(st.Revision[:])
		h.String(st.Identity.Story)
		h.String(st.Identity.Quest)
		h.String(st.Identity.Attempt)
		h.I64(x.id)
		h.String(string(st.Phase))
		h.I64(int64(st.Cursor))
		h.Int(st.Iteration)
		h.Int(st.Next)
		h.String(st.Branch)
		if st.Answers != [sequence.MaxSubChoices]uint8{} {
			h.Bytes(st.Answers[:])
		}
		h.Bool(st.Skip)
		h.U64(uint64(st.Tries))
		h.U64(math.Float64bits(x.fraction))
		h.I64(int64(x.debt))
		h.Bool(x.skip)
		h.Bool(x.stop)
		h.Bool(x.paused)
		h.Bool(x.prepared)
		h.String(x.fault)
		h.I64(x.token)
		if x.dialogueRun != 0 {
			h.I64(x.dialogueRun)
		}
		if !x.active() {
			continue
		}
		h.Int(len(x.roles))
		for _, b := range x.roles {
			id := s.sc.ID(b.Target)
			h.String(b.Role)
			h.U64(id.Hi)
			h.U64(id.Lo)
		}
	}
}
