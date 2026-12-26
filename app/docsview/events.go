//go:build aego_editor

package docsview

import (
	"fmt"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/contracts/signals"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/script/bind"
	"go.akarpov.ru/aego/script/vm"
)

const maxTryEvents = 64

type TryEvent struct {
	Name   string   `json:"name"`
	Source string   `json:"source"`
	Tick   string   `json:"tick"`
	Count  string   `json:"count"`
	Args   []string `json:"args,omitempty"`
}

type eventJournal struct {
	world       *engine.World
	selected    ids.NodeID
	node        scene.NodeHandle
	methods     map[string]uint64
	hub         signals.Hub
	connections []vm.Value
	counts      map[string]uint64
	entries     []TryEvent
}

func (j *eventJournal) methodCalled(node scene.NodeHandle, method string) {
	if j.node != node || node.IsZero() {
		return
	}
	if j.methods == nil {
		j.methods = make(map[string]uint64)
	}
	j.methods[method]++
}

func (j *eventJournal) clear() {
	for _, c := range j.connections {
		j.hub.Disconnect(c)
	}
	*j = eventJournal{}
}

func (a *App) watchSignals() {
	w := a.session.Controller().World()
	sc := a.session.Controller().Scene()
	selected := a.session.Selected()
	var id ids.NodeID
	if len(selected) == 1 {
		id = selected[0]
	}
	j := &a.events
	if j.world == w && j.selected == id {
		return
	}
	j.clear()
	j.world, j.selected = w, id
	if w == nil || sc == nil || id.IsZero() {
		return
	}
	node := sc.Handle(id)
	j.node = node
	hub, ok := engine.ServiceOf[signals.Hub](w, signals.ServiceID)
	if !ok || !sc.IsAlive(node) {
		return
	}
	j.hub = hub
	sc.ComponentsOf(node, func(typ schema.TypeID) {
		td, _ := sc.Registry().ByID(typ)
		source := signals.Source{Kind: signals.KindComponent, A: bind.NodeValue(node).A, B: uint64(typ)}
		for idx, signal := range td.Signals {
			name := td.FullName + "." + signal.Name
			conn := hub.Connect(source, idx, func(values []vm.Value) {
				if j.counts == nil {
					j.counts = make(map[string]uint64)
				}
				j.counts[name]++
				event := TryEvent{Name: name, Source: id.String(), Tick: strconv.FormatUint(w.Time.Tick(), 10), Count: strconv.FormatUint(j.counts[name], 10)}
				for i, v := range values {
					label, val := "", fmt.Sprintf("%016x:%016x", v.A, v.B)
					if i < len(signal.Params) && len(signal.Params) == len(values) {
						val = signalValue(sc, signal.Params[i], v)
						if i < len(signal.Names) {
							label = signal.Names[i] + "="
						}
					}
					event.Args = append(event.Args, label+val)
				}
				if len(j.entries) == maxTryEvents {
					copy(j.entries, j.entries[1:])
					j.entries = j.entries[:maxTryEvents-1]
				}
				j.entries = append(j.entries, event)
			})
			if !conn.IsZero() {
				j.connections = append(j.connections, conn)
			}
		}
	})
}

func signalValue(sc *scene.Scene, typ string, v vm.Value) string {
	switch typ {
	case "int":
		return strconv.FormatInt(v.Int(), 10)
	case "float":
		return strconv.FormatFloat(float64(v.Float()), 'g', -1, 32)
	case "bool":
		return strconv.FormatBool(v.Bool())
	case "NodeRef":
		h := bind.NodeOf(v)
		if sc.IsAlive(h) {
			return sc.ID(h).String()
		}
		return fmt.Sprintf("NodeRef(%d,%d)", h.Index, h.Gen)
	case "Vec2":
		return fmt.Sprintf("(%g, %g)", v.Lane(0), v.Lane(1))
	case "Vec3":
		return fmt.Sprintf("(%g, %g, %g)", v.Lane(0), v.Lane(1), v.Lane(2))
	case "Color", "Quat", "Rect":
		return fmt.Sprintf("(%g, %g, %g, %g)", v.Lane(0), v.Lane(1), v.Lane(2), v.Lane(3))
	}
	if strings.HasPrefix(typ, "AssetRef<") {
		return bind.AssetOf(v).String()
	}
	return fmt.Sprintf("%016x:%016x", v.A, v.B)
}
