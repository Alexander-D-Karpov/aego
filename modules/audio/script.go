package audio

import (
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/contracts/localplay"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/modules/dataasset/data"
	"go.akarpov.ru/aego/script/abi"
	"go.akarpov.ru/aego/script/bind"
)

func live(c *bind.Ctx) *Service {
	if c.World == nil {
		return nil
	}
	return Of(c.World)
}

func need(c *bind.Ctx) *Service {
	s := live(c)
	if s == nil {
		c.Fail("audio plays only during Play")
	}
	return s
}

func installScript(m *bind.Module, mod *Module) {
	bind.Enum[Bus](m, "Bus", bind.Member("Master", BusMaster), bind.Member("Music", BusMusic), bind.Member("Sfx", BusSfx),
		bind.Member("UI", BusUI), bind.Member("Ambience", BusAmbience), bind.Member("Voice", BusVoice))
	bind.Enum[Steal](m, "Steal", bind.Member("Oldest", StealOldest), bind.Member("Quietest", StealQuietest), bind.Member("None", StealNone))
	bind.Enum[PauseWith](m, "PauseWith", bind.Member("Game", PauseGame), bind.Member("Never", PauseNever))
	bind.Describe(m, "Bus", bind.Doc("Bus is a mixer bus: Master, Music, Sfx, UI, Ambience or Voice."))
	bind.Describe(m, "Steal", bind.Doc("Steal is what an audio event does at Max Voices: stop the oldest voice, stop the quietest, or skip the new play."))
	bind.Describe(m, "PauseWith", bind.Doc("PauseWith decides whether a sound pauses with the game or keeps playing."))
	bind.Struct[Options](m, "PlayOptions", bind.Doc("PlayOptions tune one play. Volume and Pitch 0 mean 1; Bus Master plays on the bus of the clip; Unscaled keeps playing while the game is paused."))
	bind.Handle(m, "Sound", true, soundOf, Sound.key,
		bind.Doc("Sound is a playing sound. yield s waits until it ends; a nil or finished sound is done. It is a presentation event: wait for game logic with a timer, not a sound."))

	bind.Handle(m, "Mix", false, func(k uint64) mixID { return mixID(k) }, func(h mixID) uint64 { return uint64(h) },
		bind.Doc("Mix identifies a temporary mixer snapshot owned by a node in this world."))
	bind.Func3(m, "ApplyMix", func(c *bind.Ctx, name string, priority int64, weight float32) mixID {
		s := need(c)
		if s == nil || s.replaying() {
			return 0
		}
		v, ok := SnapshotPreset(name)
		if !ok || priority < -32768 || priority > 32767 {
			c.Fail("audio: expected conversation, room or pause and a signed 16-bit priority")
			return 0
		}
		h, err := s.ApplyMix(c.Node, v, int(priority), weight)
		if err != nil {
			c.Fail(err.Error())
			return 0
		}
		return mixID(h.serial)
	}, bind.Doc("ApplyMix fades in conversation, room or pause with weight 0 to 1. Higher priority blends last. Removing the owner releases its layer."), bind.Params("name", "priority", "weight"), bind.Example("audio.ApplyMix(\"room\", 1, 0.5)"))
	bind.Func2(m, "MixWeight", func(c *bind.Ctx, id mixID, weight float32) bool {
		return id.in(live(c)).SetWeight(weight)
	}, bind.Doc("MixWeight changes the weight of a live snapshot from 0 to 1. It returns false for invalid weights and expired handles."), bind.Params("mix", "weight"))
	bind.Func1(m, "ReleaseMix", func(c *bind.Ctx, id mixID) bool {
		return id.in(live(c)).Release()
	}, bind.Doc("ReleaseMix fades out this snapshot without restoring an old player volume. Releasing it twice returns false."), bind.Params("mix"))
	bind.Func2(m, "ListenLocal", func(c *bind.Ctx, mode string, player int64) bool {
		s := need(c)
		return s != nil && player >= -1 && player < localplay.MaxSeats && s.ListenLocal(mode, int(player))
	}, bind.Doc("ListenLocal selects auto, primary or joint stereo listening. Use -1 to follow the session owner."), bind.Params("mode", "player"), bind.Example("audio.ListenLocal(\"joint\", -1)"))
	bind.Func2(m, "PlayFor", func(c *bind.Ctx, clip ClipRef, player int64) Sound {
		if s := need(c); s != nil && player >= 0 && player < localplay.MaxSeats {
			return s.PlayFor(clip.ID, int(player), c.Node)
		}
		return 0
	}, bind.Doc("PlayFor plays a personal cue once on the UI bus at the selected seat's notification volume."), bind.Params("clip", "player"), bind.Example("audio.PlayFor(Coin, 0)"))
	bind.Func1(m, "Play", func(c *bind.Ctx, clip ClipRef) Sound {
		if s := need(c); s != nil {
			return s.Play(clip.ID, Options{}, c.Node)
		}
		return 0
	}, bind.Doc("Play plays a clip on its bus. The sound stops when the node of the script is destroyed."), bind.Params("clip"), bind.Example("audio.Play(Coin)"))
	bind.Func2(m, "PlayWith", func(c *bind.Ctx, clip ClipRef, o Options) Sound {
		if s := need(c); s != nil {
			return s.Play(clip.ID, o, c.Node)
		}
		return 0
	}, bind.Doc("PlayWith plays a clip with options."), bind.Params("clip", "options"),
		bind.Example("audio.PlayWith(Step, audio.PlayOptions{Volume: 0.5, Pitch: 1.1})"))
	bind.Func2(m, "PlayAt", func(c *bind.Ctx, clip ClipRef, p mathx.Vec2) Sound {
		if s := need(c); s != nil {
			return s.PlayAt(clip.ID, p, Options{}, c.Node)
		}
		return 0
	}, bind.Doc("PlayAt plays a clip at a world position, fading and panning with the distance to the listener."), bind.Params("clip", "position"))
	bind.Func1(m, "PlayEvent", func(c *bind.Ctx, ev data.Ref[Event]) Sound {
		if s := need(c); s != nil {
			return s.PlayEvent(ev.ID, c.Node)
		}
		return 0
	}, bind.Doc("PlayEvent plays an audio event; a spatial event follows the node of the script."), bind.Params("event"), bind.Example("audio.PlayEvent(Jump)"))
	bind.Func2(m, "PlayEventAt", func(c *bind.Ctx, ev data.Ref[Event], p mathx.Vec2) Sound {
		if s := need(c); s != nil {
			return s.PlayEventAt(ev.ID, p, c.Node)
		}
		return 0
	}, bind.Doc("PlayEventAt plays an audio event at a world position."), bind.Params("event", "position"))
	bind.Func3(m, "PlayScore", func(c *bind.Ctx, ref data.Ref[MusicScore], section string, priority int64) bool {
		if priority < -1<<31 || priority >= 1<<31 {
			c.Fail("music priority exceeds int32")
			return false
		}
		if s := need(c); s != nil {
			if err := s.PlayScore(ref.ID, section, int(priority)); err != nil {
				switch err {
				case errNoOutput, errScoreBudget:
					if s.m != nil {
						s.m.warnAsset(ref.ID, err)
					}
				case errScoreLocked:
					// The caller can retry with a higher priority.
				default:
					c.Fail(err.Error())
				}
				return false
			}
			return true
		}
		return false
	}, bind.Doc("PlayScore starts an adaptive score or requests a section change. Empty section uses the entry. Equal or higher priority replaces a pending request. Returns false when the output, voice budget or priority prevents playback."), bind.Params("score", "section", "priority"))
	bind.Func3(m, "Stem", func(c *bind.Ctx, name string, on bool, seconds float32) bool {
		s := need(c)
		return s != nil && s.Stem(name, on, seconds)
	}, bind.Doc("Stem fades a synchronized layer in or out without seeking the loop. Returns false if the layer or transition is unavailable."), bind.Params("name", "enabled", "seconds"))
	bind.Func1(m, "CancelSection", func(c *bind.Ctx, priority int64) bool {
		s := need(c)
		return priority >= -1<<31 && priority < 1<<31 && s != nil && s.CancelSection(int(priority)) == nil
	}, bind.Doc("CancelSection retracts a pending transition of equal or lower priority before its boundary."), bind.Params("priority"))
	bind.Func2(m, "Music", func(c *bind.Ctx, clip ClipRef, fade float32) Sound {
		if s := need(c); s != nil {
			return s.Music(clip.ID, fade)
		}
		return 0
	}, bind.Doc("Music loops a clip on the music bus, crossfading from the music that played over seconds."), bind.Params("clip", "seconds"),
		bind.Example("audio.Music(Theme, 1.5)"))
	bind.Proc1(m, "StopMusic", func(c *bind.Ctx, fade float32) {
		if s := live(c); s != nil {
			s.StopMusic(fade)
		}
	}, bind.Doc("StopMusic fades the music out over seconds."), bind.Params("seconds"))
	bind.Func1(m, "BusVolume", func(c *bind.Ctx, b Bus) float32 {
		return mod.BusVolume(b)
	}, bind.Doc("BusVolume returns the session volume of a bus set by SetBusVolume; the player's settings are separate."), bind.Params("bus"))
	bind.Proc2(m, "SetBusVolume", func(c *bind.Ctx, b Bus, v float32) {
		mod.SetBusVolume(b, v)
	}, bind.Doc("SetBusVolume sets the session volume of a bus, on top of the player's settings; it is not saved."), bind.Params("bus", "volume"))
	bind.Proc2(m, "Mute", func(c *bind.Ctx, b Bus, on bool) {
		mod.SetBusMuted(b, on)
	}, bind.Doc("Mute silences a bus for this session."), bind.Params("bus", "on"))
	bind.Func1(m, "Builtin", func(c *bind.Ctx, name string) ClipRef {
		id, ok := asset.BuiltinAudioNamed(name)
		if !ok {
			c.Fail("audio: there is no built-in clip " + name + "; the built-in clips are Beep, Click, Hum and Melody")
			return ClipRef{}
		}
		return ClipRef{ID: id}
	}, bind.Doc("Builtin returns a clip that ships with the engine: Beep, Click, Hum (loopable) or Melody (loopable)."),
		bind.Params("name"), bind.Example(`audio.Play(audio.Builtin("Beep"))`))
	bind.Func0(m, "ListenerPosition", func(c *bind.Ctx) mathx.Vec2 {
		if s := live(c); s != nil {
			return s.Listener()
		}
		return mathx.Vec2{}
	}, bind.Doc("ListenerPosition returns the last effective listener position in world space, or zero outside Play. It includes the camera fallback when no listener is active."))
	bind.Func1(m, "WorldBusGain", func(c *bind.Ctx, bus Bus) float32 {
		return live(c).WorldBusGain(bus)
	}, bind.Doc("WorldBusGain returns the last zone-selected world-layer target for a bus, or 1 outside Play. It is not the ramped mixer output or the player's settings."), bind.Params("bus"))
	bind.Func1(m, "MixerBusGain", func(c *bind.Ctx, bus Bus) float32 {
		if s := live(c); s != nil && s.mixer() != nil {
			return s.mixer().BusGain(int(bus))
		}
		return 0
	}, bind.Doc("Returns the current gain of a mixer bus after gain ramps and mixing layers, or zero when no mixer is active."), bind.Params("bus"))
	bind.Proc1(m, "Pause", func(c *bind.Ctx, on bool) {
		if s := live(c); s != nil {
			s.PauseAll(on)
		}
	}, bind.Doc("Pause pauses or resumes every sound of this world."), bind.Params("on"))

	hm := m.Registry().HandleMethods(KindSound)
	bind.Func1(hm, "Done", func(c *bind.Ctx, h Sound) bool {
		s := live(c)
		return s == nil || s.Done(h)
	}, bind.Doc("Done reports whether the sound ended, was stopped or is nil."))
	bind.Func1(hm, "Playing", func(c *bind.Ctx, h Sound) bool {
		s := live(c)
		return s != nil && s.Playing(h)
	}, bind.Doc("Playing reports whether the sound is audible now: not done, not stopping and not paused."))
	bind.Proc1(hm, "Stop", func(c *bind.Ctx, h Sound) {
		if s := live(c); s != nil {
			s.Stop(h, 0)
		}
	}, bind.Doc("Stop ends the sound with a short fade."))
	bind.Proc2(hm, "StopFade", func(c *bind.Ctx, h Sound, sec float32) {
		if s := live(c); s != nil {
			s.Stop(h, sec)
		}
	}, bind.Doc("StopFade fades the sound out over seconds."), bind.Params("seconds"))
	bind.Proc1(hm, "Pause", func(c *bind.Ctx, h Sound) {
		if s := live(c); s != nil {
			s.Pause(h, true)
		}
	}, bind.Doc("Pause holds the sound where it is."))
	bind.Proc1(hm, "Resume", func(c *bind.Ctx, h Sound) {
		if s := live(c); s != nil {
			s.Pause(h, false)
		}
	}, bind.Doc("Resume continues a paused sound."))
	bind.Proc2(hm, "SetVolume", func(c *bind.Ctx, h Sound, v float32) {
		if s := live(c); s != nil {
			s.SetVolume(h, v)
		}
	}, bind.Doc("SetVolume changes the volume with a short ramp."), bind.Params("volume"))
	bind.Proc2(hm, "SetPitch", func(c *bind.Ctx, h Sound, p float32) {
		if s := live(c); s != nil {
			s.SetPitch(h, p)
		}
	}, bind.Doc("SetPitch changes speed and pitch, 0.25 to 4."), bind.Params("pitch"))
	bind.Proc2(hm, "SetPan", func(c *bind.Ctx, h Sound, p float32) {
		if s := live(c); s != nil {
			s.SetPan(h, p)
		}
	}, bind.Doc("SetPan pans a sound that is not spatial, -1 to 1."), bind.Params("pan"))
	bind.Func1(hm, "Position", func(c *bind.Ctx, h Sound) float32 {
		if s := live(c); s != nil {
			return s.Position(h)
		}
		return 0
	}, bind.Doc("Position returns the seconds played, within the loop for a looping sound."))
	bind.Signal(hm, "Completed", []abi.TypeRef{abi.T(abi.Bool)}, bind.Params("finished"),
		bind.Doc("Completed runs once when the sound ends: finished is false after Stop, when it was cut off, or when its node died."))
}
