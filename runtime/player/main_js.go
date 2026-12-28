//go:build js

package player

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"path"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall/js"

	"go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/core/trace"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/sdk"
)

const (
	dataGlobal    = "aegoData"
	hookGlobal    = "aegoGame"
	failGlobal    = "aegoFail"
	startedGlobal = "aegoStarted"
	replayGlobal  = "aegoReplay"
)

func Main(mods ...sdk.Module) {
	g := js.Global()
	q := g.Get("URLSearchParams").New(g.Get("location").Get("search"))
	param := func(k string) string {
		if v := q.Call("get", k); v.Type() == js.TypeString {
			return v.String()
		}
		return ""
	}
	memprof := param("memprofile") != ""
	if memprof {
		runtime.MemProfileRate = 1
	}
	b, err := TakeWebBundle(g.Get(dataGlobal))
	g.Set(dataGlobal, js.Undefined())
	if err != nil {
		fail(err.Error())
		return
	}
	if v, err := strconv.Atoi(param("gogc")); err == nil {
		debug.SetGCPercent(v)
	}
	if v, err := strconv.Atoi(param("memlimit")); err == nil && v > 0 {
		debug.SetMemoryLimit(int64(v) << 20)
	}
	replay, err := replayData(g)
	if err != nil {
		fail(err.Error())
		return
	}
	seed, _ := strconv.ParseUint(param("seed"), 10, 64)
	cfg := Config{
		Bundle: b, Profile: param("profile"), Scene: param("scene"), Debug: param("debug") != "", Seed: seed,
		Tracing: param("trace") != "", Probe: param("bench") != "", ReplayData: replay, MemProfile: memprof,
		ObserveCheckpoint: param("observeCheckpoint"),
	}
	p, err := Open(cfg, sdk.AdaptAll(mods)...)
	if err != nil {
		fail(err.Error())
		return
	}
	if name, v, ok := strings.Cut(param("benchBool"), ":"); cfg.Probe && ok {
		key := p.Settings.Key(name)
		d := p.Settings.Desc(key)
		if d == nil || d.Kind != schema.KindBool || (v != "0" && v != "1") {
			fail("invalid boolean setting for this benchmark: " + name)
			return
		}
		if err := p.Settings.Override(key, schema.Bool(v == "1")); err != nil {
			fail(err.Error())
			return
		}
	}
	expose(p)
	if f := g.Get(startedGlobal); f.Type() == js.TypeFunction {
		f.Invoke()
	}
	if err := p.Run(); err != nil {
		fail(err.Error())
	}
}

func replayData(g js.Value) ([]byte, error) {
	v := g.Get(replayGlobal)
	if v.Type() != js.TypeString {
		return nil, nil
	}
	g.Set(replayGlobal, js.Undefined())
	data, err := base64.StdEncoding.DecodeString(v.String())
	if err != nil {
		return nil, errors.New("the page input recording is not valid base64")
	}
	return data, nil
}

func fail(msg string) {
	if f := js.Global().Get(failGlobal); f.Type() == js.TypeFunction {
		f.Invoke(msg)
		return
	}
	js.Global().Get("console").Call("error", "game: "+msg)
}

func bytesOf(u js.Value, limit int64) ([]byte, error) {
	if u.Type() != js.TypeObject || !u.InstanceOf(js.Global().Get("Uint8Array")) || u.Get("byteLength").Float() > float64(limit) {
		return nil, errors.New("invalid or oversized game bytes")
	}
	out := make([]byte, u.Get("byteLength").Int())
	js.CopyBytesToGo(out, u)
	return out, nil
}

// Browser fetch resolves after the currently executing JavaScript callback returns.
type webArchiveReader struct {
	read js.Value
	size int64
}

func (r webArchiveReader) ReadAt(dst []byte, at int64) (int, error) {
	return r.ReadAtContext(context.Background(), dst, at)
}

func (r webArchiveReader) ReadAtContext(ctx context.Context, dst []byte, at int64) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if at < 0 || at > r.size || int64(len(dst)) > r.size-at {
		return 0, io.EOF
	}
	if len(dst) == 0 {
		return 0, nil
	}
	done := make(chan error, 1)
	success := js.FuncOf(func(_ js.Value, values []js.Value) any {
		if len(values) != 1 || values[0].Type() != js.TypeObject || !values[0].InstanceOf(js.Global().Get("Uint8Array")) || values[0].Get("byteLength").Float() != float64(len(dst)) {
			done <- io.ErrUnexpectedEOF
		} else {
			js.CopyBytesToGo(dst, values[0])
			done <- nil
		}
		return nil
	})
	failure := js.FuncOf(func(_ js.Value, values []js.Value) any {
		message := "game archive request failed"
		if len(values) != 0 {
			message += ": " + js.Global().Get("String").Invoke(values[0]).String()
		}
		done <- errors.New(message)
		return nil
	})
	defer success.Release()
	defer failure.Release()
	var controller, signal js.Value
	if ctx.Done() != nil {
		controller = js.Global().Get("AbortController").New()
		signal = controller.Get("signal")
	}
	r.read.Invoke(float64(at), len(dst), signal).Call("then", success, failure)
	select {
	case err := <-done:
		if err != nil {
			return 0, err
		}
	case <-ctx.Done():
		controller.Call("abort")
		// Wait for the promise to settle before releasing the callbacks and returning dst.
		<-done
		return 0, ctx.Err()
	}
	return len(dst), nil
}

// TakeWebBundle copies the loader manifest and retains the archive reader for streaming.
func TakeWebBundle(v js.Value) (*Bundle, error) {
	if v.Type() != js.TypeObject {
		return nil, errors.New("the page did not load the game data")
	}
	manifest, err := bytesOf(v.Get("manifest"), bundle.MaxManifestBytes)
	if err != nil {
		return nil, err
	}
	b := &Bundle{Manifest: manifest, Files: map[string][]byte{}}

	add := func(remote, read js.Value) error {
		if remote.Type() != js.TypeObject || remote.Get("size").Type() != js.TypeNumber || remote.Get("path").Type() != js.TypeString || read.Type() != js.TypeFunction {
			return errors.New("invalid game archive descriptor")
		}
		n := remote.Get("size").Float()
		name := remote.Get("path").String()
		if !(n > 0 && n <= 1<<32) || n != float64(int64(n)) || b.remote[name].reader != nil {
			return errors.New("duplicate or invalid archive")
		}
		if b.remote == nil {
			b.remote = map[string]remoteArchive{}
		}
		b.remote[name] = remoteArchive{name: name, size: int64(n), reader: webArchiveReader{read, int64(n)}}
		return nil
	}
	if all := v.Get("archives"); all.Type() == js.TypeObject {
		if !js.Global().Get("Array").Call("isArray", all).Bool() || all.Length() == 0 || all.Length() > bundle.MaxPackages || v.Get("archive").Type() == js.TypeObject {
			return nil, errors.New("invalid web package set")
		}
		b.generation = v.Get("generation").String()
		for i := 0; i < all.Length(); i++ {
			item := all.Index(i)
			if item.Type() != js.TypeObject || item.Get("generation").String() != b.generation {
				return nil, errors.New("mixed package generations")
			}
			if err := add(item, item.Get("read")); err != nil {
				return nil, err
			}
		}
	} else if remote := v.Get("archive"); remote.Type() == js.TypeObject {
		if err := add(remote, v.Get("readArchive")); err != nil {
			return nil, err
		}
	}
	files := v.Get("files")
	if files.Type() != js.TypeObject {
		return nil, errors.New("invalid game files")
	}
	keys := js.Global().Get("Object").Call("keys", files)
	if keys.Length() > 65536 || len(b.remote) > 0 && keys.Length() > 0 {
		return nil, errors.New("invalid game file inventory")
	}
	left := int64(1<<31 - 1)
	for i := 0; i < keys.Length(); i++ {
		k := keys.Index(i).String()
		raw, err := bytesOf(files.Get(k), left)
		if err != nil {
			return nil, err
		}
		left -= int64(len(raw))
		b.Files[k] = raw
	}
	return b, nil
}

func (p *Player) userPath(name string) (string, bool) {
	if p.profileDir == "" {
		return "", false
	}
	return path.Join(p.profileDir, path.Clean("/"+name)), true
}

type contextLoser interface {
	SimulateLoss(lose bool) bool
}

func expose(p *Player) {
	api := js.Global().Get("Object").New()
	api.Set("menuOpen", js.FuncOf(func(js.Value, []js.Value) any {
		world := p.Engine.MainWorld()
		if v, ok := engine.ServiceOf[inputactions.SystemMenu](world, inputactions.SystemMenuID); ok && v.Opened() {
			return true
		}
		router, ok := engine.ServiceOf[inputactions.ModalState](world, inputactions.RouterID)
		return ok && router.ModalOpen()
	}))
	api.Set("frames", js.FuncOf(func(js.Value, []js.Value) any {
		return float64(p.Engine.MainWorld().Time.Frame())
	}))
	api.Set("stats", js.FuncOf(func(js.Value, []js.Value) any {
		data, err := json.Marshal(struct {
			Stats
			ActiveSeconds float64 `json:"activeSeconds"`
		}{p.Stats(), p.Engine.Platform().Now()})
		if err != nil {
			return js.Null()
		}
		return string(data)
	}))
	if p.cfg.Probe {
		api.Set("boolSetting", js.FuncOf(func(_ js.Value, a []js.Value) any {
			if len(a) == 1 {
				k := p.Settings.Key(a[0].String())
				if d := p.Settings.Desc(k); d != nil && d.Kind == schema.KindBool {
					return p.Settings.Bool(k)
				}
			}
			return nil
		}))
	}
	api.Set("frameLimit", js.FuncOf(func(_ js.Value, a []js.Value) any {
		if len(a) > 0 {
			p.Engine.SetFrameLimit(a[0].Float())
		}
		return nil
	}))
	api.Set("pixelRatio", js.FuncOf(func(_ js.Value, a []js.Value) any {
		if l, ok := p.Engine.Window().(platform.PixelRatioLimiter); ok && len(a) > 0 {
			l.SetMaxPixelRatio(a[0].Float())
			return true
		}
		return false
	}))
	api.Set("allocs", js.FuncOf(func(js.Value, []js.Value) any {
		r := p.Allocs()
		if r == nil {
			return js.Null()
		}
		data, err := json.Marshal(r)
		if err != nil {
			return js.Null()
		}
		return string(data)
	}))
	api.Set("lockstep", js.FuncOf(func(_ js.Value, a []js.Value) any {
		p.Engine.SetLockstep(len(a) > 0 && a[0].Truthy())
		return nil
	}))
	api.Set("window", js.FuncOf(func(_ js.Value, a []js.Value) any {
		if len(a) < 4 {
			return false
		}
		opened, closed := a[2], a[3]
		return p.Window(uint64(a[0].Int()), uint64(a[1].Int()), func() { opened.Invoke() }, func(s, e Stats) {
			sj, _ := json.Marshal(s)
			ej, _ := json.Marshal(e)
			closed.Invoke(string(sj), string(ej))
		})
	}))
	api.Set("resetMax", js.FuncOf(func(js.Value, []js.Value) any {
		p.ResetMaxReal()
		return nil
	}))
	api.Set("trace", js.FuncOf(func(js.Value, []js.Value) any {
		t := p.Engine.Trace()
		if !t.Enabled() {
			return js.Null()
		}
		var b bytes.Buffer
		if err := trace.WriteChrome(&b, t, t.Snapshot(t.Frames())); err != nil {
			return js.Null()
		}
		return b.String()
	}))
	api.Set("loseContext", js.FuncOf(func(_ js.Value, a []js.Value) any {
		l, ok := p.Engine.GPU().(contextLoser)
		return ok && len(a) > 0 && l.SimulateLoss(a[0].Truthy())
	}))
	api.Set("pads", js.FuncOf(func(js.Value, []js.Value) any {
		in := p.Engine.Input()
		out := js.Global().Get("Array").New()
		for i := 0; i < input.MaxPads; i++ {
			if in.PadConnected(i) {
				o := js.Global().Get("Object").New()
				o.Set("name", in.PadName(i))
				o.Set("leftX", float64(in.PadAxisValue(i, input.PadLeftX)))
				out.Call("push", o)
			}
		}
		return out
	}))
	api.Set("userRead", js.FuncOf(func(_ js.Value, a []js.Value) any {
		if len(a) == 0 {
			return js.Null()
		}
		at, ok := p.userPath(a[0].String())
		if !ok {
			return js.Null()
		}
		data, err := platform.UserFiles().ReadFile(at)
		if err != nil {
			return js.Null()
		}
		return string(data)
	}))
	api.Set("userWrite", js.FuncOf(func(_ js.Value, a []js.Value) any {
		if len(a) < 2 {
			return "userWrite needs a name and a text"
		}
		at, ok := p.userPath(a[0].String())
		if !ok {
			return "there is no player profile"
		}
		if err := platform.UserFiles().WriteFile(at, []byte(a[1].String())); err != nil {
			return err.Error()
		}
		return js.Null()
	}))
	api.Set("mixStats", js.FuncOf(func(js.Value, []js.Value) any {
		m := audio.ModuleOf(p.Engine)
		if m == nil {
			return js.Null()
		}
		st := m.Stats()
		o := js.Global().Get("Object").New()
		o.Set("mixMaxUs", float64(st.MixMax.Microseconds()))
		o.Set("mixAvgUs", float64(st.MixAvg.Microseconds()))
		o.Set("voices", st.Voices)
		o.Set("underruns", float64(st.Underruns))
		o.Set("blocks", float64(st.Blocks))
		return o
	}))
	js.Global().Set(hookGlobal, api)
}
