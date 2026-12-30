//go:build aego_export_smoke && !js

package export

import (
	"bytes"
	"context"
	"errors"
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"weak"

	"go.akarpov.ru/aego/app/export/content"
	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/gameui"
	"go.akarpov.ru/aego/modules/savegame"
	"go.akarpov.ru/aego/modules/savegame/save"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/platform/headless"
	raw "go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/runtime/player"
	"go.akarpov.ru/aego/tests/fixture"
)

func chapterEditions(t *testing.T, layout string) (episode, episode, episode) {
	t.Helper()
	p := episodeProject(t, "multiple")
	smallEpisode(t, p)
	var err error
	p.MainScene, err = ids.ParseAssetID("15200000000000000000000000000101")
	if err != nil {
		t.Fatal(err)
	}
	opt := Options{Split: layout == "multiple", SinglePackage: layout == "single"}
	full := exportEpisodeWith(t, p, layout, opt)
	materialDependencyPNG(t, p, "assets/antenna.png", color.NRGBA{B: 90, A: 255})
	future := exportEpisodeWith(t, p, layout, opt)
	removeNightWatch(t, p, "assets/antenna.png", "assets/voice/incident.en.radio.wav")
	base := exportEpisodeWith(t, p, "single", opt)
	plan, err := content.Compare(base.Catalog, full.Catalog)
	if err != nil || len(plan.Added) < 4 || plan.Transfer == 0 {
		t.Fatal(plan, err)
	}
	if err := os.Rename(p.Root, p.Root+".offline"); err != nil {
		t.Fatal(err)
	}
	return base, full, future
}

func removeNightWatch(t *testing.T, p *project.Project, extra ...string) {
	t.Helper()
	files := []string{"scenes/night-watch.aescene", "assets/night-watch.aedialogue", "assets/night-watch.aeui"}
	for _, file := range append(files, extra...) {
		for _, suffix := range []string{"", ".meta"} {
			if err := os.Remove(filepath.Join(p.Root, file+suffix)); err != nil {
				t.Fatal(err)
			}
		}
	}
	const yard = "scenes/yard.aescene"
	var lines [][]byte
	for _, line := range bytes.Split(readEpisodeFile(t, p.Root, yard), []byte("\n")) {
		if !bytes.Contains(line, []byte("tiles.SceneInstance")) {
			lines = append(lines, line)
		}
	}
	putEpisodeFile(t, p.Root, yard, bytes.Join(lines, []byte("\n")))
}

func openChapter(t *testing.T, store string, e episode, slots *save.Store) *player.Player {
	t.Helper()
	g := startChapter(t, store, e, slots)
	t.Cleanup(g.Close)
	stepYard(t, g)
	return g
}

func startChapter(t *testing.T, store string, e episode, slots *save.Store) *player.Player {
	t.Helper()
	g, err := player.Open(player.Config{Data: filepath.Join(store, e.Revision), Headless: true, NoProfile: true, Logger: log.Nop(), Seed: 42, FrameTime: 1.0 / 60})
	if err != nil {
		t.Fatal(err)
	}
	g.Engine.SetService(persistence.StoreID, slots)
	return g
}

func stepYard(t *testing.T, g *player.Player) {
	t.Helper()
	if !g.Step() || len(g.Scripts.Faults()) != 0 {
		t.Fatal(g.Engine.Err(), g.Scripts.Faults())
	}
}

func visitChapter(t *testing.T, g *player.Player) {
	t.Helper()
	id, err := ids.ParseAssetID(strings.TrimPrefix(watchPackage, "level:"))
	if err != nil {
		t.Fatal(err)
	}
	if err := g.LoadScene(id); err != nil {
		t.Fatal(err)
	}
	button := expectNightWatch(t, g, "watchNext", "Keep listening")
	pos, err := gameui.Of(g.Engine.MainWorld()).ClickPoint(gameui.Address{Element: button.Element.String()})
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []platform.EventKind{platform.EvMouseDown, platform.EvMouseUp} {
		g.Engine.Platform().(*headless.Platform).Push(platform.Event{Kind: kind, Mouse: raw.MouseEvent{Pos: pos, Button: raw.MouseLeft}})
		stepYard(t, g)
	}
	expectNightWatch(t, g, "", watchResponse)
}

const watchResponse = "I flashed my lamp twice. The other light flashed twice, too."

func expectNightWatch(t *testing.T, g *player.Player, action, text string) gameui.ElementInfo {
	t.Helper()
	for range 20 {
		stepYard(t, g)
		ui := gameui.Of(g.Engine.MainWorld())
		for _, node := range g.Scene.PreOrder() {
			for _, el := range ui.Elements(node) {
				if el.Visible && el.Enabled && el.Action == action && el.Text == text {
					return el
				}
			}
		}
	}
	t.Fatal("missing dialogue in installed chapter", text)
	return gameui.ElementInfo{}
}

func chapterSave(t *testing.T, full episode) *save.Store {
	t.Helper()
	store := t.TempDir()
	full.install(t, store)
	slots := save.NewMemoryStore()
	g := openChapter(t, store, full, slots)
	visitChapter(t, g)
	s := savegame.Of(g.Engine.MainWorld())
	if err := s.ApplyFacts([]aetext.Field{{Name: "coins", Value: aetext.Int(47)}}); err != nil {
		t.Fatal(err)
	}
	doc, err := s.Capture("night")
	if err != nil {
		t.Fatal(err)
	}
	if err := slots.WriteGame("night", doc); err != nil {
		t.Fatal(err)
	}
	g.Close()
	return slots
}

func checkRepeatedChapter(t *testing.T) {
	base, full, future := chapterEditions(t, "multiple")
	store := t.TempDir()
	// Rotate the chapter out of current and previous so its only owner is the open player.
	for _, e := range []episode{full, base, future} {
		e.install(t, store)
	}
	check := func(want string) {
		t.Helper()
		report, err := content.Cache(t.Context(), store)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range report.Entries {
			if entry.Name == full.Revision {
				if entry.Keep != want {
					t.Fatalf("chapter held by %q, want %q", entry.Keep, want)
				}
				return
			}
		}
		t.Fatal("missing cached chapter")
	}
	cycle := func() weak.Pointer[player.Player] {
		g := startChapter(t, store, full, save.NewMemoryStore())
		defer g.Close()
		stepYard(t, g)
		visitChapter(t, g)
		check("busy")
		return weak.Make(g)
	}
	check("")
	cycle()
	check("")
	fixture.SampleLifetime(t, 0)
	var players []weak.Pointer[player.Player]
	for i := 1; i <= 100; i++ {
		players = append(players, cycle())
		check("")
		if i%25 == 0 {
			fixture.SampleLifetime(t, i)
			for _, p := range players {
				if p.Value() != nil {
					t.Fatal("retained closed player", i)
				}
			}
			clear(players)
			players = players[:0]
		}
	}
	if err := content.RemoveCached(t.Context(), store, full.Revision); err != nil {
		t.Fatal(err)
	}
}

func TestEpisodeChapter(t *testing.T) {
	for _, layout := range []string{"single", "multiple"} {
		t.Run(layout, func(t *testing.T) {
			base, full, future := chapterEditions(t, layout)
			saved := chapterSave(t, full)
			raw, err := saved.Read("night")
			if err != nil {
				t.Fatal(err)
			}
			for _, cache := range []string{"cold", "warm"} {
				for _, mode := range []string{"full", "range"} {
					t.Run(cache+"/"+mode, func(t *testing.T) {
						path := strings.Join([]string{layout, cache, mode}, "/")
						checkChapter(t, base, full, future, raw, cache, mode, path)
					})
				}
			}
		})
	}
}

func checkChapter(t *testing.T, base, full, future episode, raw []byte, cache, mode, path string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	store, slots := t.TempDir(), save.NewMemoryStore()
	base.install(t, store)
	if err := slots.Write("night", raw, nil); err != nil {
		t.Fatal(err)
	}
	if cache == "warm" {
		g := openChapter(t, store, base, slots)
		g.Close()
		if out, err := content.Stage(ctx, base.dir, store, base.Revision, content.DefaultQuota); err != nil || out.Resumed != base.Bytes {
			t.Fatal("base cache", out, err)
		}
	}
	g := openChapter(t, store, base, slots)
	if g.SceneID().String() != "15200000000000000000000000000101" || g.Scene.Find(g.Scene.Root(), "Relay cart").IsZero() {
		t.Fatal("wrong base scene")
	}
	if report, err := content.Cache(ctx, store); err != nil || report.Bytes != base.Bytes || len(report.Entries) != 1 {
		t.Fatal(report, err)
	}
	doc, err := slots.Load("night")
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.Meta.CheckContent(g.Engine.MainWorld().ContentSet()); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{strings.TrimPrefix(watchPackage, "level:"), "16ea0000000000000000000000000002", "16ea0000000000000000000000000003", "15d20000000000000000000000000001", episodeVoice} {
		id, err := ids.ParseAssetID(key)
		if _, ok := g.Data.Index.Lookup(id); err != nil || ok {
			t.Fatal("base contains exclusive content", key, err)
		}
	}
	t.Logf("chapter %s/offline checked", path)
	checkMissingChapter(t, ctx, g, slots, doc, raw)
	t.Logf("chapter %s/missing-chapter checked", path)
	trial := downloadChapter(t, ctx, store, mode, base, full, g)
	g.Close()
	dest := openChapter(t, store, full, slots)
	restoreChapter(t, dest, slots, doc, raw)
	if sel, err := content.Select(ctx, store, trial.Trial, false); err != nil || sel.Previous != base.Revision || sel.Current != full.Revision {
		t.Fatal(sel, err)
	}
	dest.Close()
	t.Logf("chapter %s/request checked", path)
	clearChapterCache(t, ctx, store, base, full, future)
	t.Logf("chapter %s/clear checked", path)
	status, err := content.Status(store)
	if err != nil || status.Current != full.Revision || status.Trial != "" {
		t.Fatal(status, err)
	}
	restarted := openChapter(t, store, full, slots)
	restoreChapter(t, restarted, slots, doc, raw)
	restarted.Close()
	t.Logf("chapter %s/offline-start checked", path)
}

func checkMissingChapter(t *testing.T, ctx context.Context, g *player.Player, slots *save.Store, doc *save.Doc, raw []byte) {
	t.Helper()
	s := savegame.Of(g.Engine.MainWorld())
	old := g.Scene
	if err := s.Apply(doc); errs.CodeOf(err) != errs.AssetNotFound || !strings.Contains(err.Error(), "chapter") {
		t.Fatal("expected chapter recovery before validating dialogue", err)
	}
	if err := s.Load("night"); err != nil {
		t.Fatal(err)
	}
	s.Flush()
	for range 3 {
		stepYard(t, g)
	}
	if _, ok := s.Global("coins"); ok || g.Scene != old {
		t.Fatal("missing scene mutated world")
	}
	if err := g.LoadScene(doc.Meta.Scene); err == nil || !strings.Contains(err.Error(), "restore") {
		t.Fatal("no recovery instructions", err)
	}
	id, err := s.RequestWrite("night")
	if err != nil {
		t.Fatal(err)
	}
	s.Flush()
	for s.WriteStatus(id) == "pending" {
		if ctx.Err() != nil {
			t.Fatal(ctx.Err())
		}
		stepYard(t, g)
		runtime.Gosched()
	}
	if s.WriteStatus(id) != "failed" {
		t.Fatal("would replace saved progress", s.WriteStatus(id))
	}
	if b, err := slots.Read("night"); err != nil || !bytes.Equal(b, raw) {
		t.Fatal("save changed", err)
	}
}

func restoreChapter(t *testing.T, g *player.Player, slots *save.Store, doc *save.Doc, raw []byte) {
	t.Helper()
	s := savegame.Of(g.Engine.MainWorld())
	if err := s.Load("night"); err != nil {
		t.Fatal(err)
	}
	s.Flush()
	for range 4 {
		stepYard(t, g)
	}
	expectNightWatch(t, g, "", watchResponse)
	v, ok := savegame.Of(g.Engine.MainWorld()).Global("coins")
	if g.SceneID() != doc.Meta.Scene || !ok || v.Int != 47 {
		t.Fatal("missing saved progress", v, g.SceneID())
	}
	if b, err := slots.Read("night"); err != nil || !bytes.Equal(b, raw) {
		t.Fatal("slot changed on retry", err)
	}
}

func downloadChapter(t *testing.T, ctx context.Context, store, mode string, base, full episode, g *player.Player) content.Result {
	t.Helper()
	host := episodeHost{episode: full, mode: mode}
	waiting, release := make(chan struct{}, 1), make(chan struct{})
	srv := httptest.NewServer(http.StripPrefix("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".aepak") {
			select {
			case waiting <- struct{}{}:
			default:
			}
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		}
		host.ServeHTTP(w, r)
	})))
	defer srv.Close()
	q := content.NewQueue(store)
	defer q.Close()
	job, err := q.Request(srv.URL+"/", full.Revision, content.DefaultQuota, content.Foreground)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	case <-job.Done():
		_, err := job.Wait(ctx)
		t.Fatal("download skipped", err)
	case <-waiting:
	}
	progress := job.Progress()
	if progress.Phase != content.Downloading || progress.Total != full.Bytes || progress.Verified < full.Files[0].Size || progress.Verified >= full.Bytes {
		t.Fatal(progress)
	}
	stepYard(t, g)
	if status, err := content.Status(store); err != nil || status.Current != base.Revision || status.Trial != "" {
		t.Fatal(status, err)
	}
	close(release)
	out, err := job.Wait(ctx)
	if err != nil || out.Trial != full.Revision || out.Current != base.Revision || out.Received != host.received.Load() || out.Transferred == 0 {
		t.Fatal(out, err)
	}
	if final := job.Progress(); final.Phase != content.Ready || final.Verified != full.Bytes {
		t.Fatal(final)
	}
	if g.Data.Generation != base.Generation {
		t.Fatal("live player switched package sets")
	}
	for _, f := range full.Files {
		if !bytes.Equal(readEpisodeFile(t, full.dir, f.Path), readEpisodeFile(t, out.Directory, f.Path)) {
			t.Fatal("installed bytes", f.Path)
		}
	}
	return out
}

func clearChapterCache(t *testing.T, ctx context.Context, store string, base, full, future episode) {
	t.Helper()
	if err := content.Pin(ctx, store, full.Revision, true); err != nil {
		t.Fatal(err)
	}
	if err := content.RemoveCached(ctx, store, full.Revision); err == nil {
		t.Fatal("deleted pinned version")
	}
	if err := content.RemoveCached(ctx, store, base.Revision); err == nil {
		t.Fatal("deleted rollback")
	}
	partial, cancel := context.WithCancel(ctx)
	defer cancel()
	partial = content.WithTrace(partial, func(point content.Checkpoint) {
		if point.Step == content.BlockVerified && point.Revision == future.Revision {
			cancel()
		}
	})
	if _, err := content.Stage(partial, future.dir, store, future.Revision, content.DefaultQuota); !errors.Is(err, context.Canceled) {
		t.Fatal("update was not interrupted", err)
	}
	id := future.Revision + ".part"
	if report, err := content.Cache(ctx, store); err != nil || report.Removable != future.Files[0].Size {
		t.Fatal("wrong removable bytes", report, err)
	}
	if err := content.RemoveCached(ctx, store, id); err != nil {
		t.Fatal(err)
	}
	report, err := content.Cache(ctx, store)
	if err != nil || report.Bytes != base.Bytes+full.Bytes || report.Removable != 0 {
		t.Fatal(report, err)
	}
}
