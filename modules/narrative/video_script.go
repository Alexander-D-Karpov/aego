package narrative

import (
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/script/bind"
)

func installVideo(m *bind.Module) {
	bind.Func3(m, "Play", func(c *bind.Ctx, root scene.NodeHandle, element string, clip asset.Ref[asset.Video]) int64 {
		id, err := Of(c.World).PlayVideo(c.Node, root, element, clip.ID)
		if err != nil {
			c.FailErr(err)
		}
		return id
	}, bind.Params("root", "image", "clip"), bind.Doc("Play opens a movie on a named Image under a UI Root. The caller owns the returned player ID."))
	for _, q := range []struct{ name, action, doc string }{
		{"Pause", "pause", "Pause holds the displayed picture and stops its sound."},
		{"Resume", "play", "Resume continues from the current picture or replays a finished movie."},
		{"Stop", "stop", "Stop clears the picture, cancels reads and stops sound."},
		{"Retry", "retry", "Retry opens the selected clip again from the start."},
		{"Release", "release", "Release stops playback and retires the player ID."},
	} {
		bind.Func1(m, q.name, func(c *bind.Ctx, id int64) bool { return Of(c.World).ControlVideo(c.Node, id, q.action, 0) }, bind.Params("player"), bind.Doc(q.doc))
	}
	bind.Func2(m, "Seek", func(c *bind.Ctx, id, ns int64) bool { return Of(c.World).ControlVideo(c.Node, id, "seek", ns) }, bind.Params("player", "nanoseconds"), bind.Doc("Seek requests a clip-relative position in nanoseconds. The end of the clip is exclusive."))
	bind.Func2(m, "Volume", func(c *bind.Ctx, id, percent int64) bool {
		return Of(c.World).ControlVideo(c.Node, id, "volume", percent)
	}, bind.Params("player", "percent"), bind.Doc("Volume sets the level from 0 to 100 percent before the Voice bus."))
	bind.Func1(m, "Status", func(c *bind.Ctx, id int64) string {
		state, _, ok := Of(c.World).VideoState(c.Node, id)
		if !ok {
			return "released"
		}
		return string(state.Phase)
	}, bind.Params("player"), bind.Doc("Status reports preparing, ready, playing, buffering, paused, seeking, ended, stopped, failed or released."))
	bind.Func1(m, "Error", func(c *bind.Ctx, id int64) string {
		state, _, ok := Of(c.World).VideoState(c.Node, id)
		if ok && state.Err != nil {
			return state.Err.Error()
		}
		return ""
	}, bind.Params("player"), bind.Doc("Error returns the last failure for this player or an empty string."))
	for _, q := range []struct{ name, doc string }{
		{"Position", "Position returns the playhead in nanoseconds from the clip In point."},
		{"Duration", "Duration returns the selected clip length in nanoseconds."},
		{"Drift", "Drift returns the latest audio offset from the playhead in nanoseconds."},
	} {
		bind.Func1(m, q.name, func(c *bind.Ctx, id int64) int64 {
			state, drift, _ := Of(c.World).VideoState(c.Node, id)
			switch q.name {
			case "Position":
				return state.Position
			case "Duration":
				return state.Duration
			}
			return drift
		}, bind.Params("player"), bind.Doc(q.doc))
	}
}
