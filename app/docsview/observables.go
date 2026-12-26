//go:build aego_editor

package docsview

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/contracts/shapes2d"
	"go.akarpov.ru/aego/core/curve"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/modules/camera"
	"go.akarpov.ru/aego/modules/gameplay"
	"go.akarpov.ru/aego/modules/gameui"
	actions "go.akarpov.ru/aego/modules/input"
	"go.akarpov.ru/aego/modules/particles"
	"go.akarpov.ru/aego/modules/physics"
	physworld "go.akarpov.ru/aego/modules/physics/world"
	"go.akarpov.ru/aego/modules/render2d"
	"go.akarpov.ru/aego/modules/savegame/save"
	"go.akarpov.ru/aego/modules/tiles"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/sceneio"
)

// observeValue reads actual runtime state; it does not execute an action or manufacture a result for the contract harness.
func (a *App) observeValue(sc *scene.Scene, node scene.NodeHandle, component, field string) (any, error) {
	w := a.session.Controller().World()
	if prefix, id, ok := strings.Cut(field, ":"); ok && strings.HasPrefix(prefix, "Screen.") {
		host := gameui.Of(w)
		placed := host.Placement(host.Find(host.Root(node), id))
		for _, el := range host.Elements(node) {
			if el.Placement != placed {
				continue
			}
			switch prefix {
			case "Screen.Text":
				if el.Role == "textInput" {
					return nil, fmt.Errorf("private text field")
				}
				return el.Text, nil
			case "Screen.Item":
				return el.Item, nil
			case "Screen.Open":
				return el.Open, nil
			case "Screen.Focus":
				return el.Focus[0], nil
			case "Screen.Selection":
				return el.Selection, nil
			case "Screen.Value":
				return el.Value, nil
			case "Screen.Width":
				return el.Bounds.W, nil
			}
		}
		return nil, fmt.Errorf("unavailable UI observable %s", field)
	}
	if name, ok := strings.CutPrefix(field, "Parameter:"); ok {
		td, registered := sc.Registry().ByName(component)
		if !registered {
			return nil, fmt.Errorf("unknown component %s", component)
		}
		parameter, err := sc.Types().BindProperty(sc, node, td.ID, name)
		if err != nil {
			return nil, err
		}
		var value schema.Value
		if !parameter.Valid(sc, node) || !parameter.Get(sc, node, &value) {
			return nil, fmt.Errorf("unavailable parameter %s", name)
		}
		return scalarValue(sc.Registry(), value, "")
	}
	if method, ok := strings.CutPrefix(field, "Method.Count:"); ok {
		td, valid := sc.Registry().ByName(component)
		if valid && a.events.node == node {
			for _, desc := range td.ScriptMethods {
				if desc.Name == method {
					return a.events.methods[component+"."+method], nil
				}
			}
		}
		return nil, fmt.Errorf("unknown method on selected component: %s.%s", component, method)
	}
	if event, ok := strings.CutPrefix(field, "Signal.Count:"); ok {
		td, ok := sc.Registry().ByName(component)
		if ok && a.events.node == node {
			for _, signal := range td.Signals {
				if signal.Name == event {
					return a.events.counts[component+"."+event], nil
				}
			}
		}
		return nil, fmt.Errorf("unknown component signal %s.%s", component, event)
	}
	if base, ok := strings.CutSuffix(field, ".SHA256"); ok {
		value, err := a.observeValue(sc, node, component, base)
		if err != nil {
			return nil, err
		}
		raw, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf("%s is not a serialized string", base)
		}
		return fmt.Sprintf("%x", sha256.Sum256([]byte(raw))), nil
	}
	if at, ok := strings.CutPrefix(field, "BodyAt:"); ok {
		path, metric, found := strings.Cut(at, ":")
		if !found || path == "" || len(path) > 256 {
			return nil, fmt.Errorf("invalid body observable %q", field)
		}
		node = sc.Find(sc.Root(), path)
		if node.IsZero() {
			return nil, fmt.Errorf("missing body %q", path)
		}
		field = "Physics." + metric
	}
	if coords, ok := strings.CutPrefix(field, "Map.CellTileset:"); ok {
		x, y, valid := strings.Cut(coords, ",")
		cx, errX := strconv.ParseInt(x, 10, 32)
		cy, errY := strconv.ParseInt(y, 10, 32)
		tm, found := scene.Get[tiles.Tilemap2D](sc, node)
		if !valid || errX != nil || errY != nil || !found {
			return nil, fmt.Errorf("invalid tilemap cell observable %q", field)
		}
		layer, err := tm.LayerStateChecked()
		if err != nil {
			return nil, err
		}
		return layer.GetCell(tiles.CellCoord{X: int32(cx), Y: int32(cy)}).Ref.Tileset.String(), nil
	}
	switch field {
	case "Physics.AnchorAX", "Physics.AnchorBX", "Physics.JointLength", "Physics.JointAngle":
		kind := physworld.JointDistance
		if component == "physics.RevoluteJoint2D" {
			kind = physworld.JointRevolute
		}
		if sim := physics.SimOf(w); sim != nil {
			if joint, ok := sim.JointOf(node, kind); ok {
				if field == "Physics.JointAngle" {
					if angle, ok := sim.World().RevoluteAngle(joint); ok {
						return angle, nil
					}
				} else if a, b, ok := sim.World().JointAnchors(joint); ok {
					switch field {
					case "Physics.AnchorAX":
						return a.X, nil
					case "Physics.AnchorBX":
						return b.X, nil
					default:
						return a.Sub(b).Len(), nil
					}
				}
			}
		}
	case "Physics.Contacts", "Physics.Mass", "Physics.CenterX", "Physics.VelocityX", "Physics.VelocityY", "Physics.AngularVelocity":
		if sim := physics.SimOf(w); sim != nil {
			if h, ok := sim.BodyOf(node); ok {
				switch field {
				case "Physics.Contacts":
					count := 0
					sim.World().Contacts(h, func(c physworld.Contact) bool {
						if c.Touching {
							count++
						}
						return true
					})
					return count, nil
				case "Physics.Mass", "Physics.CenterX":
					mass, _, center, ok := sim.World().BodyMass(h)
					if ok {
						if field == "Physics.Mass" {
							return mass, nil
						}
						return center.X, nil
					}
				default:
					v, spin, ok := sim.World().BodyVelocity(h)
					if ok {
						switch field {
						case "Physics.VelocityX":
							return v.X, nil
						case "Physics.VelocityY":
							return v.Y, nil
						default:
							return spin, nil
						}
					}
				}
			}
		}
	case "Screen.Overflow":
		for _, issue := range gameui.Of(w).AuditText(node) {
			if issue.Reason == "overflow" {
				return true, nil
			}
		}
		return false, nil
	case "Screen.SafeWidth":
		v := gameui.Of(w).Inspect(node)
		if v.Canvas.W <= 0 {
			return 0, nil
		}
		return int(math.Round(100 * float64(v.Safe.W/v.Canvas.W))), nil
	case "Screen.Language":
		return gameui.Of(w).Language(), nil
	case "Screen.Caption":
		_, active := gameui.Of(w).ActiveCaption(-1)
		return active, nil
	case "Screen.Paused":
		return w.Time.Paused(), nil
	case "Screen.Buttons":
		return gameui.Of(w).Inspect(node).Buttons, nil
	case "Screen.Front":
		return gameui.Of(w).Inspect(node).Front, nil
	case "Screen.Seats", "Screen.Reserved":
		s := actions.Of(w)
		count := 0
		if s != nil {
			for p := range s.Players() {
				seat := s.Seat(p)
				if field == "Screen.Seats" && seat.Status == "ready" || field == "Screen.Reserved" && seat.Status == "reserved" {
					count++
				}
			}
		}
		return count, nil
	case "Screen.Cameras", "Screen.Columns":
		count := 0
		var x float32
		if c := camera.Of(w); c != nil {
			for p := range 4 {
				if v, ok := c.View("seat" + strconv.Itoa(p)); ok {
					if count == 0 || field == "Screen.Cameras" || v.Viewport.X != x {
						count++
					}
					x = v.Viewport.X
				}
			}
		}
		return count, nil
	case "Screen.FocusCount":
		count := 0
		scene.Query1[gameui.UIRoot](sc).Each(func(n scene.NodeHandle, c *gameui.UIRoot) {
			f := gameui.Of(w).Inspect(n).Focused
			if c.Player >= 0 && int(c.Player) < len(f) && f[c.Player] {
				count++
			}
		})
		return count, nil
	case "Screen.Focused":
		return gameui.Of(w).Inspect(node).Focused[0], nil
	case "Node.X":
		return float64(sc.WorldPosition(node).X), nil
	case "Node.Y":
		return float64(sc.WorldPosition(node).Y), nil
	case "Node.HasPresentationPose":
		_, active := sc.PresentationLocal(node)
		return active, nil
	case "Node.Rotation":
		return float64(sc.Local(node).Rotation), nil
	case "Node.ScaleX":
		return float64(sc.Local(node).Scale.X), nil
	case "Node.Enabled":
		return sc.Enabled(node), nil
	case "Geometry.VertexCount", "Geometry.SecondVertexID":
		if p, ok := scene.Get[tiles.PolygonMesh2D](sc, node); ok {
			if field == "Geometry.VertexCount" {
				return len(p.Vertices), nil
			}
			if len(p.Vertices) > 1 {
				return p.Vertices[1].ID, nil
			}
			return nil, nil
		}
	case "Geometry.ShadowContours":
		if source, ok := engine.ServiceOf[shapes2d.OcclusionSource](w, shapes2d.OcclusionSourceID); ok {
			count := 0
			_, err := source.VisitOccluders(func(id ids.NodeID) bool { return id == sc.ID(node) }, func(_ shapes2d.ID, _ ids.NodeID, _ []mathx.Vec2, _ bool) bool { count++; return true })
			return count, err
		}
	case "Geometry.Contours", "Geometry.Closed", "Geometry.PointCount":
		if provider, ok := engine.ServiceOf[shapes2d.Provider](w, shapes2d.ServiceID); ok {
			var buf shapes2d.Buffer
			if err := provider.Append(sc.ID(node), component, &buf); err != nil && !errors.Is(err, shapes2d.ErrMissingShape) {
				return nil, err
			}
			switch field {
			case "Geometry.Closed":
				return len(buf.Contours) > 0 && buf.Contours[0].Closed, nil
			case "Geometry.PointCount":
				return len(buf.Points), nil
			}
			return len(buf.Contours), nil
		}
	case "Map.LogicalCells", "Map.KeystonePinned":
		if tm, ok := scene.Get[tiles.Tilemap2D](sc, node); ok {
			if field == "Map.LogicalCells" {
				g, err := tm.IntGridMapChecked()
				return len(g), err
			}
			locks, err := tm.LockedMapChecked()
			return locks[tiles.CellCoord{Y: -4}], err
		}
	case "Map.KeystoneTile", "Map.RecipeSeed":
		if tm, ok := scene.Get[tiles.Tilemap2D](sc, node); ok {
			if field == "Map.KeystoneTile" {
				l, err := tm.LayerStateChecked()
				if err != nil {
					return nil, err
				}
				return l.GetCell(tiles.CellCoord{Y: -4}).Ref.Tile, nil
			}
			if tm.NoiseRecipe == "" {
				return "", nil
			}
			recipe, err := tiles.DecodeElevationRecipe(tm.NoiseRecipe)
			if err != nil {
				return nil, err
			}
			return strconv.FormatInt(recipe.Config.Seed, 10), nil
		}
	case "Map.PaintedCells":
		if tm, ok := scene.Get[tiles.Tilemap2D](sc, node); ok {
			layer, err := tm.LayerStateChecked()
			if err != nil {
				return nil, err
			}
			count := 0
			for _, coord := range layer.ChunkCoords(nil) {
				count += layer.Chunk(coord).NonEmptyCount()
			}
			return count, nil
		}
	case "World.PlayerX":
		if player := sc.Find(sc.Root(), "Player"); !player.IsZero() {
			return sc.WorldPosition(player).X, nil
		}
	case "Levels.Fading":
		if levels := tiles.LevelsOf(w); levels != nil {
			return levels.PortalFadeAlpha() > 0, nil
		}
	case "Levels.Active", "Levels.Visited":
		if levels := tiles.LevelsOf(w); levels != nil {
			counters := make(map[string]uint64)
			levels.ProbeCounters(counters)
			if field == "Levels.Active" {
				return counters["tiles.levels.active"], nil
			}
			return counters["tiles.levels.visited"], nil
		}
	case "Navigation.Status", "Navigation.PathEndX", "Navigation.PathEndY", "Navigation.VelocityX":
		if agent, ok := scene.Get[tiles.NavAgent2D](sc, node); ok {
			switch field {
			case "Navigation.Status":
				return agent.Status().String(), nil
			case "Navigation.VelocityX":
				return float64(agent.Velocity().X), nil
			}
			path := agent.Waypoints()
			if len(path) == 0 {
				return nil, nil
			}
			if field == "Navigation.PathEndX" {
				return float64(path[len(path)-1].X), nil
			}
			return float64(path[len(path)-1].Y), nil
		}
	case "Save.RespawnPointX":
		if store, ok := engine.Service[*save.Store](a.e, persistence.StoreID); ok && store != nil {
			if !store.Exists("respawn-trial") {
				return nil, nil
			}
			doc, err := store.Load("respawn-trial")
			if err != nil {
				return nil, err
			}
			if section, ok := doc.Section(gameplay.ID + ".respawn"); ok {
				for _, block := range section.Node.Blocks {
					ref, has := block.Field("node")
					point, found := block.Field("point")
					if has && ref.Str == sc.ID(node).String() && found && len(point.List) == 2 {
						return point.List[0].AsFloat(), nil
					}
				}
			}
			return nil, nil
		}
	case "World.Paused":
		return w.Time.Paused(), nil
	case "World.Nodes":
		return sc.Stats().Alive - 1, nil
	case "World.PrefabInstances":
		count := 0
		for _, h := range sc.PreOrder() {
			if sc.IsAlive(h) {
				if _, ok := sceneio.InstanceOf(sc, h); ok {
					count++
				}
			}
		}
		return count, nil
	case "LiveParticles", "Particles.Emitting", "Particles.Playing", "Particles.Emitted":
		if component == particles.NameSystem {
			if s := particles.Of(w); s != nil {
				switch field {
				case "Particles.Emitting":
					return s.Emitting(node), nil
				case "Particles.Playing":
					return s.Playing(node), nil
				case "Particles.Emitted":
					return s.Emitted(node), nil
				}
				return s.Count(node), nil
			}
		}
	case "Audio.SourceLength", "Audio.SourceGain", "Audio.SourcePan", "Audio.SourcePitch", "Audio.SourceBus", "Audio.SourceLoop", "Audio.SourcePauseWithGame":
		if s := audio.Of(w); s != nil {
			if field == "Audio.SourceLength" {
				return s.SourceLength(node), nil
			}
			var info audio.VoiceInfo
			s.EachVoice(func(v audio.VoiceInfo) {
				if v.Owner == node && v.Source {
					info = v
				}
			})
			switch field {
			case "Audio.SourceGain":
				return info.Gain, nil
			case "Audio.SourcePan":
				return info.Pan, nil
			case "Audio.SourcePitch":
				return info.Pitch, nil
			case "Audio.SourceBus":
				return info.Bus, nil
			case "Audio.SourceLoop":
				return info.Loop, nil
			default:
				return info.PausedWithGame, nil
			}
		}
	case "Audio.ListenerIsSelected":
		if s := audio.Of(w); s != nil {
			return s.ListenerNode() == node, nil
		}
	case "Audio.ZoneSend", "Audio.ZoneWeight", "Audio.ZoneFade", "Audio.ZoneExit":
		if s := audio.Of(w); s != nil {
			z := s.Zone(node)
			switch field {
			case "Audio.ZoneSend":
				return z.Send, nil
			case "Audio.ZoneWeight":
				return z.Weight, nil
			case "Audio.ZoneFade":
				return z.Fade, nil
			default:
				return z.Exit, nil
			}
		}
	case "Audio.MusicTarget":
		if s := audio.Of(w); s != nil {
			return float64(s.WorldBusGain(audio.BusMusic)), nil
		}
	case "Audio.WorldGain":
		if zone, ok := scene.Get[audio.AudioZone2D](sc, node); ok {
			if s := audio.Of(w); s != nil {
				return float64(s.WorldBusGain(zone.Bus)), nil
			}
		}
	case "Audio.Voices":
		if s := audio.Of(w); s != nil {
			return s.Voices(), nil
		}
	case "Gameplay.Hits", "Gameplay.Deaths", "Gameplay.Respawns", "Gameplay.Pickups":
		if s := gameplay.Of(w); s != nil {
			st := s.Stats()
			switch field {
			case "Gameplay.Hits":
				return st.Hits, nil
			case "Gameplay.Deaths":
				return st.Deaths, nil
			case "Gameplay.Respawns":
				return st.Respawns, nil
			default:
				return st.Pickups, nil
			}
		}
	case "Camera.ActiveName", "Camera.CenterX", "Camera.RenderX", "Camera.PixelAlignedX", "Camera.Zoom":
		if s := camera.Of(w); s != nil {
			switch field {
			case "Camera.ActiveName":
				if h := s.Active(""); sc.IsAlive(h) {
					return sc.Name(h), nil
				}
				return "", nil
			case "Camera.PixelAlignedX":
				if v, ok := s.View(""); ok {
					pixels := float64(s.Render("").Position.X * v.EffectiveZoom())
					return math.Abs(pixels-math.Round(pixels)) < 1e-4, nil
				}
				return false, nil
			case "Camera.RenderX":
				return float64(s.Render("").Position.X), nil
			case "Camera.CenterX":
				return float64(s.Logical("").Position.X), nil
			default:
				return float64(s.Logical("").Zoom), nil
			}
		}
	case "Camera.Trauma":
		if s := camera.Of(w); s != nil {
			return float64(s.Trauma("")), nil
		}
	}
	if tag, ok := strings.CutPrefix(field, "Tags.Count."); ok && scene.ValidTag(tag) {
		out := make([]scene.NodeHandle, sc.Stats().Alive)
		return sc.WithTag(tag, out), nil
	}
	if name, ok := strings.CutPrefix(field, "Material."); ok && name != "" {
		v, err := render2d.GetMaterialParameter(sc, node, name)
		if err != nil {
			return nil, err
		}
		return scalarValue(sc.Registry(), v, "")
	}
	if slot, ok := strings.CutPrefix(field, "Save.Transform."); ok && slot != "" {
		st, ok := engine.Service[*save.Store](a.e, persistence.StoreID)
		if !ok || st == nil {
			return nil, fmt.Errorf("the Try memory save store is unavailable")
		}
		if !st.Exists(slot) {
			return false, nil
		}
		doc, err := st.Load(slot)
		if err != nil {
			return nil, err
		}
		for _, n := range doc.Nodes {
			if n.Label != sc.ID(node).String() {
				continue
			}
			for _, b := range n.Blocks {
				if b.Head == "transform" || b.Head == "transform3d" {
					return true, nil
				}
			}
		}
		return false, nil
	}
	td, ok := sc.Registry().ByName(component)
	if !ok {
		return nil, fmt.Errorf("observable component is not registered: %s", component)
	}
	name, axis, _ := strings.Cut(field, ".")
	for i := range td.Fields {
		fd := &td.Fields[i]
		if strings.EqualFold(fd.Name, name) {
			v, err := sc.GetProperty(node, td.ID, fd.ID)
			if err != nil {
				return nil, err
			}
			return scalarValue(sc.Registry(), v, axis)
		}
	}
	return nil, fmt.Errorf("observable field is missing: %s.%s", component, field)
}

func scalarValue(reg *schema.Registry, v schema.Value, axis string) (any, error) {
	if axis != "" {
		if v.Kind == schema.KindVec2 {
			switch axis {
			case "X":
				return float64(v.V.X), nil
			case "Y":
				return float64(v.V.Y), nil
			}
		}
		return nil, fmt.Errorf("observable kind %s has no axis %s", v.Kind, axis)
	}
	switch v.Kind {
	case schema.KindBool:
		return v.I != 0, nil
	case schema.KindInt64:
		if v.I > 1<<53-1 || v.I < -(1<<53-1) {
			return strconv.FormatInt(v.I, 10), nil
		}
		return v.I, nil
	case schema.KindInt32, schema.KindEnum:
		return v.I, nil
	case schema.KindFloat32, schema.KindFloat64:
		return v.F, nil
	case schema.KindString:
		return v.S, nil
	case schema.KindAssetRef:
		return v.Asset.String(), nil
	case schema.KindNodeRef:
		return v.Node.String(), nil
	case schema.KindVec2:
		return []float64{float64(v.V.X), float64(v.V.Y)}, nil
	case schema.KindVec3:
		return []float32{v.V3.X, v.V3.Y, v.V3.Z}, nil
	case schema.KindVec4:
		return []float32{v.V4.X, v.V4.Y, v.V4.Z, v.V4.W}, nil
	case schema.KindColor:
		return []float32{v.C.R, v.C.G, v.C.B, v.C.A}, nil
	case schema.KindRect:
		return []float32{v.R.X, v.R.Y, v.R.W, v.R.H}, nil
	case schema.KindCurve:
		out := map[string]any{}
		c := v.Cv
		if c.Ease != curve.None {
			out["ease"] = c.Ease.String()
		}
		if c.Pre != curve.WrapClamp {
			out["pre"] = c.Pre.String()
		}
		if c.Post != curve.WrapClamp {
			out["post"] = c.Post.String()
		}
		if len(c.Keys) > 0 {
			keys := make([][6]any, len(c.Keys))
			for i, k := range c.Keys {
				keys[i] = [6]any{k.T, k.V, k.In, k.Out, k.Interp.String(), k.Tangent.String()}
			}
			out["keys"] = keys
		}
		return out, nil
	case schema.KindStruct:
		if v.Obj == nil {
			return nil, fmt.Errorf("missing struct object")
		}
		td, ok := reg.ByID(v.Obj.Type)
		if !ok || len(td.Fields) != len(v.Obj.Fields) {
			return nil, fmt.Errorf("invalid struct descriptor")
		}
		out := make(map[string]any, len(td.Fields))
		for i, fd := range td.Fields {
			member, err := scalarValue(reg, v.Obj.Fields[i], "")
			if err != nil {
				return nil, fmt.Errorf("%s: %w", fd.Name, err)
			}
			out[fd.Name] = member
		}
		return out, nil
	case schema.KindList:
		out := make([]any, len(v.List))
		for i, item := range v.List {
			value, err := scalarValue(reg, item, "")
			if err != nil {
				return nil, err
			}
			out[i] = value
		}
		return out, nil
	}
	return nil, fmt.Errorf("observable kind %s is not supported", v.Kind)
}
