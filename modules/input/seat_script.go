package input

import (
	"go.akarpov.ru/aego/contracts/localplay"
	"go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/script/bind"
)

func (s *Service) RemapP(p int, action string, slot int, binding, policy string) error {
	st := s.keys.Store
	if st == nil || s.lobby != nil && !s.Seat(p).Connected() {
		return bad("no active profile for this seat")
	}
	d := st.Edit()
	plan, err := s.Plan(p, action, slot, binding, func(id string) []string {
		var values []string
		for _, v := range d.Value(st.Key(id)).List {
			values = append(values, v.S)
		}
		return values
	})
	if err != nil {
		return err
	}
	edits := plan.Replace
	switch policy {
	case "reject":
		if len(plan.Conflicts) != 0 {
			return bad("binding conflict")
		}
	case "replace":
	case "swap":
		edits = plan.Swap
	default:
		return bad("expected reject, replace or swap")
	}
	if len(edits) == 0 {
		return bad("unsafe binding change")
	}
	for _, change := range edits {
		if err = d.Set(st.Key(change.Setting), settings.Strings(change.Slots...)); err != nil {
			return err
		}
	}
	return d.Apply()
}

func installSeats(m *bind.Module) {
	seat := func(c *bind.Ctx, p int64) *Service {
		s := Of(c.World)
		if s == nil || p < 0 || p >= int64(s.Players()) {
			c.Fail("invalid local player")
			return nil
		}
		return s
	}
	bind.Func1(m, "StartLobby", func(c *bind.Ctx, mode string) bool {
		s := Of(c.World)
		return s != nil && s.StartLobby(mode)
	}, bind.Params("mode"), bind.Doc("StartLobby enables explicit join for two or more seats. Use mixed, pads, mixedTouch or practice. In mixedTouch, tap to join seat zero and tap again to confirm while no player is ready. In practice, J joins a simulated pad, K confirms and U disconnects."), bind.Example("input.StartLobby(\"mixed\")"))
	bind.Func0(m, "LobbyNotice", func(c *bind.Ctx) string {
		if s := Of(c.World); s != nil {
			_, msg := s.LobbyNotice()
			return msg
		}
		return ""
	}, bind.Doc("LobbyNotice returns the latest seat transition or confirm, taken or full."), bind.Example("notice := input.LobbyNotice()"))
	bind.Func1(m, "RejoinSelection", func(c *bind.Ctx, dev int64) int64 {
		if s := Of(c.World); s != nil && dev >= 0 && dev < 256 {
			return int64(s.RejoinSelection(int(dev)))
		}
		return -1
	}, bind.Params("device"), bind.Doc("RejoinSelection returns the proposed seat for a device or -1 outside confirmation."), bind.Example("place := input.RejoinSelection(1)"))
	bind.Func0(m, "Layout", func(c *bind.Ctx) string {
		if s := Of(c.World); s != nil {
			return s.Layout()
		}
		return "shared"
	}, bind.Doc("Layout returns the selected local viewport mode."), bind.Example("mode := input.Layout()"))
	bind.Func0(m, "Players", func(c *bind.Ctx) int64 {
		if s := Of(c.World); s != nil {
			return int64(s.Players())
		}
		return 0
	},
		bind.Doc("Players returns the number of configured seats including free places."), bind.Example("count := input.Players()"))
	bind.Func0(m, "SessionOwner", func(c *bind.Ctx) int64 {
		if s := Of(c.World); s != nil {
			return int64(s.SessionOwner())
		}
		return -1
	},
		bind.Doc("SessionOwner returns the seat controlling shared settings or -1 while nobody is connected."), bind.Example("owner := input.SessionOwner()"))
	bind.Func1(m, "SeatState", func(c *bind.Ctx, p int64) string {
		if s := seat(c, p); s != nil {
			return s.Seat(int(p)).Status
		}
		return ""
	},
		bind.Doc("SeatState reports free, joined, ready or reserved for a logical player."), bind.Params("player"), bind.Example("playing := input.SeatState(0) == \"ready\""))
	bind.Func1(m, "SeatEpoch", func(c *bind.Ctx, p int64) int64 {
		if s := seat(c, p); s != nil {
			return int64(s.Seat(int(p)).Epoch)
		}
		return 0
	},
		bind.Doc("SeatEpoch increases when the seat joins, changes readiness, disconnects or leaves."), bind.Params("player"), bind.Example("epoch := input.SeatEpoch(0)"))
	bind.Func2(m, "ReadyP", func(c *bind.Ctx, p int64, ready bool) bool {
		s := seat(c, p)
		return s != nil && s.ReadyP(int(p), ready)
	},
		bind.Doc("ReadyP changes readiness for a connected lobby seat."), bind.Params("player", "ready"), bind.Example("input.ReadyP(0, true)"))
	bind.Func1(m, "LeaveP", func(c *bind.Ctx, p int64) bool { s := seat(c, p); return s != nil && s.LeaveP(int(p)) },
		bind.Doc("LeaveP releases one confirmed lobby seat and keeps the other seat numbers."), bind.Params("player"), bind.Example("input.LeaveP(0)"))
	bind.Func2(m, "SeatActor", func(c *bind.Ctx, p int64, h scene.NodeHandle) bool {
		s := seat(c, p)
		return s != nil && c.Scene != nil && c.Scene.IsAlive(h) && s.SeatActor(int(p), c.Scene.ID(h))
	},
		bind.Doc("SeatActor links a seat to a stable actor ID for framing, streaming and listening."), bind.Params("player", "actor"), bind.Example("input.SeatActor(0, node)"))
	bind.Func1(m, "SetLayout", func(c *bind.Ctx, mode string) bool {
		s := Of(c.World)
		return s != nil && s.SetLayout(mode, localplay.Viewports{})
	},
		bind.Doc("SetLayout selects shared, auto, horizontal or vertical views in a local session."), bind.Params("mode"), bind.Example("input.SetLayout(\"auto\")"))
	bind.Func1(m, "ActiveDeviceP", func(c *bind.Ctx, p int64) int64 {
		if s := seat(c, p); s != nil {
			return int64(s.ActiveDevice(int(p)))
		}
		return -1
	},
		bind.Doc("ActiveDeviceP reports the current device index or -1. Use seat numbers for persistent identity."), bind.Params("player"), bind.Example("device := input.ActiveDeviceP(0)"))
	bind.Func2(m, "GlyphP", func(c *bind.Ctx, p int64, name string) string {
		if s, i, ok := lookup(c, p, name); ok {
			return s.GlyphP(i, name)
		}
		return ""
	},
		bind.Doc("GlyphP returns the binding hint for the player's active device."), bind.Params("player", "action"), bind.Example("hint := input.GlyphP(0, \"Jump\")"))
	bind.Func2(m, "SetContextP", func(c *bind.Ctx, p int64, name string) bool {
		s := seat(c, p)
		if s == nil {
			return false
		}
		if name == "" {
			return s.SetContextsP(int(p))
		}
		return s.SetContextsP(int(p), name)
	},
		bind.Doc("SetContextP adds a personal context over the shared stack. An empty name removes the personal context."), bind.Params("player", "context"), bind.Example("input.SetContextP(0, \"Menu\")"))
	bind.Func5(m, "RemapP", func(c *bind.Ctx, p int64, name string, slot int64, binding, policy string) bool {
		s := seat(c, p)
		return s != nil && slot >= 0 && slot < 64 && s.RemapP(int(p), name, int(slot), binding, policy) == nil
	}, bind.Doc("RemapP saves a slot after checking the reject, replace or swap conflict policy. A failed change leaves the profile intact."), bind.Params("player", "action", "slot", "binding", "policy"), bind.Example("input.RemapP(0, \"Jump\", 0, \"Key.J\", \"reject\")"))
}
