package dialogue

import (
	"errors"
	"math"
	"slices"
	"strings"
	"testing"

	"go.akarpov.ru/aego/format/aetext"
)

type storage struct {
	aetext.Node
	writes int
	fail   bool
}

func (s *storage) Global(k string) (aetext.Value, bool) { return s.Field(k) }
func (s *storage) ApplyFacts(changes []aetext.Field) error {
	if s.fail {
		return errors.New("read-only")
	}
	for _, f := range changes {
		s.SetField(f.Name, f.Value)
	}
	s.writes++
	return nil
}

const exchange = `dialogue version=1 {
 variables=[
 {name="hasKey" scope="global" type="bool" default=true},
 {name="fuses" scope="player" type="int" default=2},
 {name="price" scope="parameter" type="int" default=1},
 {name="channel" scope="session" type="enum" members=["a","b"] default="a"},
 {name="scratch" scope="local" type="int" default=6},
 {name="delta" scope="local" type="float" default=0.5},
 {name="note" scope="session" type="string" default="answer"},
 {name="speaker" scope="session" type="ref" optional=true default=""}
 ]
 entry id="enter" {name="main" next={id="e0" to="ask"}}
 choice id="ask" {
 ticks=2 timeout={id="late" to="expired"}
 fallback={id="no" to="empty"}
 option id="buy" {text="shop.buy" once=true
 visible={all=[{visited="enter"},{not={var="hasKey" op="eq" value=false}}]}
 enabled={any=[{var="fuses" op="ge" value={from="price"}},{var="channel" op="eq" value="b"}]}
 reason="shop.poor" next={id="pay" to="prepare"}}
 option id="listen" {text="shop.listen" next={id="redo" to="ask"}}
 }
 set id="prepare"{var="scratch" value=9 next={id="e1" to="send"}}
 call id="send" {entry="payEntry" args={price={from="scratch"}} next={id="e2" to="verify"}}
 entry id="payEntry"{name="sell" next={id="e3" to="count"}}
 add id="count"{var="fuses" value=-1 next={id="e4" to="askBank"}}
 call id="askBank"{entry="bank" args={price=42} next={id="e5" to="after"}}
 entry id="bank"{name="reserve" next={id="e6" to="confirm"}}
 wait id="confirm"{event="debit" ticks=9 timeout={id="denied" to="back"} next={id="e7" to="tune"}}
 set id="tune"{var="channel" value="b" next={id="e8" to="back"}}
 return id="back"{}
 branch id="after"{if={var="price" op="eq" value=9} next={id="e9" to="back"} otherwise={id="retry" to="askBank"}}
 switch id="verify"{var="channel" default={id="e10" to="empty"}
 case {value="b" next={id="e11" to="timer"}}}
 wait id="timer"{ticks=1 next={id="e12" to="ok"}}
 end id="ok"{result="done"}
 end id="empty"{result="empty"}
 end id="expired"{result="late"}
}`

func program(t *testing.T, source string) *Graph {
	t.Helper()
	d, err := Parse([]byte(source), "exchange")
	if err != nil {
		t.Fatal(err)
	}
	g, err := Decode(d.Binary(), "exchange")
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func openStore(t *testing.T, g *Graph, store *storage) *Run {
	t.Helper()
	run, err := g.StartWith("main", 11, 7, 2, store, nil)
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func TestTypedOffers(t *testing.T) {
	store := new(storage)
	g := program(t, exchange)
	r := openStore(t, g, store)
	if r.Count() != 2 || store.writes != 0 {
		t.Fatal(r.Snapshot())
	}
	for i := 0; i < 3; i++ {
		if changed, err := r.Refresh(r.Ticket()); err != nil || changed || store.writes != 0 {
			t.Fatal(err)
		}
	}
	old := r.Ticket()
	store.SetField("player.2.fuses", aetext.Int(0))
	if err := r.Choose(old, "buy"); err != ErrChanged || r.Ticket() == old {
		t.Fatal(err, r.Snapshot())
	}
	disabled, _ := r.Offer(0)
	if disabled.Enabled || disabled.Reason != "shop.poor" || r.Choose(old, "listen") != ErrStale || r.Choose(r.Ticket(), "buy") != ErrOption {
		t.Fatal("disabled answer")
	}
	store.SetField("hasKey", aetext.Bool(false))
	if r.Choose(r.Ticket(), "buy") != ErrChanged || r.Count() != 1 || len(r.Snapshot().Used) != 0 {
		t.Fatal("hidden choice")
	}
	for i := 0; i < 2; i++ {
		if r.Choose(r.Ticket(), "listen") != nil || r.Count() != 1 || store.writes != 0 {
			t.Fatal("repeatable option")
		}
	}
	hidden := strings.Replace(exchange, `text="shop.listen"`, `text="shop.listen" visible={var="hasKey" op="eq" value=true}`, 1)
	if r = openStore(t, program(t, hidden), store); r.Result() != "empty" {
		t.Fatal("fallback", r.Snapshot())
	}
}

func TestNestedRestore(t *testing.T) {
	g := program(t, exchange)
	store := new(storage)
	r := openStore(t, g, store)
	t0 := r.Ticket()
	if r.Tick(t0) != nil || r.Choose(t0, "buy") != nil || r.Tick(t0) != ErrStale || r.Choose(t0, "listen") != ErrStale {
		t.Fatal("last legal tick")
	}
	if value, _ := store.Global("player.2.fuses"); value.Int != 1 || store.writes != 1 {
		t.Fatal("payment missing")
	}
	if v, _ := r.Value("price"); v.Int != 42 || r.Event() != "debit" {
		t.Fatal(v, r.Snapshot())
	}
	ticket := r.Ticket()
	if r.Tick(ticket) != nil {
		t.Fatal("tick")
	}
	s := r.Snapshot()
	if len(s.Stack) != 2 || s.Remaining != 8 || !slices.Equal(s.Used, []string{"buy"}) {
		t.Fatal(s)
	}
	cursor := aetext.Write(&aetext.Node{Head: "state", Fields: []aetext.Field{{Name: "data", Value: s.Cursor()}}})
	n, err := aetext.Parse(cursor, "save")
	if err != nil {
		t.Fatal(err, string(cursor))
	}
	body, _ := n.Field("data")
	s.Values = nil
	s.Stack = nil
	s.Visited = nil
	s.Remaining = 0
	if err = s.ReadCursor(body); err != nil {
		t.Fatal(err)
	}
	if r.Cancel(ticket) != nil || r.Signal(ticket, "debit") != ErrStale || r.Cancel(ticket) != ErrStale {
		t.Fatal("cancel")
	}
	r, err = g.RestoreWith(s, 8, store)
	if err != nil {
		t.Fatal(err)
	}
	if r.Signal(ticket, "debit") != ErrStale || r.Signal(r.Ticket(), "other") != ErrStale {
		t.Fatal("late")
	}
	token := r.Ticket()
	if err = r.Signal(token, "debit"); err != nil || r.Signal(token, "debit") != ErrStale || r.Event() != "" || r.Phase() != Wait {
		t.Fatal(err, r.Snapshot())
	}
	if v, _ := r.Value("price"); v.Int != 1 {
		t.Fatal(v)
	}
	if v, _ := r.Value("scratch"); v.Int != 9 {
		t.Fatal(v)
	}
	if r.Tick(r.Ticket()) != nil || r.Result() != "done" || store.writes != 1 {
		t.Fatal("timer")
	}
	s.Stack[0].Call = "gone"
	if _, err = g.RestoreWith(s, 9, store); err == nil {
		t.Fatal("bad call stack")
	}
	r = openStore(t, g, store)
	ticket = r.Ticket()
	if err := r.Tick(ticket); err != nil || r.Phase() != Choice {
		t.Fatal("expired before the deadline", err, r.Phase())
	}
	if r.Tick(ticket) != nil || r.Result() != "late" || r.Choose(ticket, "buy") != ErrStale {
		t.Fatal("timeout")
	}
}

func TestGuardErrors(t *testing.T) {
	for _, p := range [][2]string{
		{`op="ge"`, `op="maybe"`},
		{`var="fuses"`, `var="unknown"`},
		{`value="b"`, `value="missing"`},
		{`type="ref" optional=true`, `type="ref" optional=false`},
		{`{visited="enter"}`, `{visited="missing"}`},
		{`ticks=2`, `ticks=0`},
		{`reason="shop.poor"`, `reason=1`},
		{`value=-1`, `value=0.25`},
		{`args={price=42}`, `args={channel="b"}`},
		{`entry="bank"`, `entry="enter"`},
	} {
		if _, err := Parse([]byte(strings.Replace(exchange, p[0], p[1], 1)), "bad"); err == nil {
			t.Error(p)
		}
	}
	store := new(storage)
	store.SetField("player.2.fuses", aetext.Int(math.MaxInt64))
	overflow := strings.Replace(exchange, `value=-1`, `value=1`, 1)
	r := openStore(t, program(t, overflow), store)
	if err := r.Choose(r.Ticket(), "buy"); err == nil || !strings.Contains(err.Error(), "overflow") || r.Phase() != Failed || store.writes != 0 || len(r.Snapshot().Used) != 0 {
		t.Fatal(err)
	}
	store.fail = true
	r = openStore(t, program(t, exchange), store)
	if err := r.Choose(r.Ticket(), "buy"); err == nil || r.Phase() != Failed || store.writes != 0 || len(r.Snapshot().Used) != 0 {
		t.Fatal("rejected update")
	}
}

func TestBoundedLoops(t *testing.T) {
	loop := strings.Replace(exchange, `to="tune"`, `to="loop"`, 1)
	loop = strings.Replace(loop, `set id="tune"`, `branch id="loop"{if={visited="enter"} next={id="spin" to="loop"} otherwise={id="escape" to="tune"}}
 set id="tune"`, 1)
	g := program(t, loop)
	if len(g.Warnings()) == 0 {
		t.Fatal("missing cycle warning")
	}
	store := new(storage)
	r := openStore(t, g, store)
	if err := r.Choose(r.Ticket(), "buy"); err != nil {
		t.Fatal(err)
	}
	if err := r.Signal(r.Ticket(), "debit"); err == nil || r.Phase() != Failed || !strings.Contains(err.Error(), "budget") {
		t.Fatal(err)
	}
	recursive := strings.Replace(exchange, `entry="bank"`, `entry="payEntry"`, 1)
	r = openStore(t, program(t, recursive), store)
	if err := r.Choose(r.Ticket(), "buy"); err == nil || !strings.Contains(err.Error(), "stack") || store.writes != 1 {
		t.Fatal(err, store.writes)
	}
}

func TestTypedResult(t *testing.T) {
	source := `dialogue version=1 {
 variables=[{name="value" type="int" scope="local" default=0},
 {name="out" type="int" scope="session" default=0},
 {name="title" type="string" scope="session" default="test"}]
 entry id="main" {name="start" returns="out" next={id="init" to="calc"}}
 call id="calc" {entry="helper" store="out" next={id="done" to="exit"}}
 entry id="helper" {name="helper" returns="value" next={id="begin" to="change"}}
 set id="change"{var="value" value=42 next={id="send" to="return"}}
 return id="return"{value="value"}
 end id="exit"{result="complete" value="out"}
 }`
	g := program(t, source)
	r, err := g.Start("start", 1, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := r.ResultValue()
	if !ok || got.Int != 42 {
		t.Fatal(got)
	}
	if local, _ := r.Value("value"); local.Int != 0 {
		t.Fatal("local leaked")
	}
	snapshot := r.Snapshot()
	if err = snapshot.ReadCursor(snapshot.Cursor()); err != nil {
		t.Fatal(err)
	}
	restored, err := g.Restore(snapshot, 2)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok = restored.ResultValue(); !ok || got.Int != 42 {
		t.Fatal(got)
	}
	for _, pair := range [][2]string{{`store="out"`, `store="title"`}, {`returns="value"`, `returns="title"`}, {`value="out"`, `value="title"`}} {
		if _, err = Parse([]byte(strings.Replace(source, pair[0], pair[1], 1)), "broken"); err == nil {
			t.Error("mismatch", pair)
		}
	}
}

func TestTypedEventIsAtomic(t *testing.T) {
	source := strings.Replace(exchange, `event="debit"`, `event="debit" receive="note"`, 1)
	r := openStore(t, program(t, source), new(storage))
	if err := r.Choose(r.Ticket(), "buy"); err != nil {
		t.Fatal(err)
	}
	ticket := r.Ticket()
	if err := r.Deliver(ticket, "debit", aetext.Bool(true)); err == nil || r.Ticket() != ticket || r.Phase() != Wait {
		t.Fatal("invalid payload consumed event")
	}
	if err := r.Deliver(ticket, "debit", aetext.String("ok")); err != nil {
		t.Fatal(err)
	}
	if v, err := r.Value("note"); err != nil || v.Str != "ok" || r.Deliver(ticket, "debit", aetext.String("old")) != ErrStale {
		t.Fatal("stale event overwrote result")
	}
}
