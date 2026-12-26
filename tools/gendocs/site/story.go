package site

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.akarpov.ru/aego/project/remoteexample"
)

const storyID = "last-signal"

func storyProject(root string) (*TrySource, error) {
	s := &TrySource{EntryScene: "scenes/main.aescene", Modules: []string{"audio", "gameui", "input", "narrative", "physics", "save", "script", "tiles"}, Files: map[string][]byte{}}
	limits := remoteexample.DefaultLimits()
	refs := map[string]bool{}
	ref := regexp.MustCompile(`(?:asset\("|"Base": "|"(?:ru|en)": ")([a-f0-9]{32})"`)
	var size int64
	err := filepath.WalkDir(root, func(path string, dir fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		name = filepath.ToSlash(name)
		if name == "." {
			return nil
		}
		top, _, _ := strings.Cut(name, "/")
		if top != "assets" && top != "scenes" && top != "scripts" {
			if dir.IsDir() {
				return filepath.SkipDir
			}
			if name != "project.aego" && name != "README.md" {
				return nil
			}
		}
		if dir.IsDir() {
			return nil
		}
		stat, err := dir.Info()
		if err != nil {
			return err
		}
		size += stat.Size()
		if !stat.Mode().IsRegular() || stat.Size() > limits.FileBytes || size > limits.ExpandedBytes || len(s.Files) >= limits.Files {
			return fmt.Errorf("unexpected source or size in story project %s", name)
		}
		blob, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		s.Files[name] = blob
		switch filepath.Ext(name) {
		case ".png", ".wav", ".mkv":
			return nil
		}
		for _, m := range ref.FindAllSubmatch(blob, -1) {
			refs[string(m[1])] = true
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for id := range refs {
		s.AssetRefs = append(s.AssetRefs, id)
	}
	slices.Sort(s.AssetRefs)
	return s, nil
}

type lesson struct{ page, id, icon, en, ru, hint, how string }

var stories = []lesson{
	{"aego/dialogue", "dialogue", "cue.choice", "Open the airlock", "Открыть шлюз", "Ask Mira about the storm. Restore both relays and compare the replies.", "Расспросите Миру о буре. Почините оба реле и сравните ответы."},
	{"aego/dialogue", "line", "cue.captions", "Direct Mira’s call", "Записать вызов Миры", "Slow down the text, change the first expression and listen to a different take.", "Замедлите печать, смените начальное выражение лица и послушайте другой дубль."},
	{"aego/sequence", "sequence", "file.sequence", "Cut the airlock shot", "Смонтировать открытие шлюза", "Drag the clip end and the reward marker. Skip just before and after it to check the payout.", "Передвиньте границу клипа и маркер награды. Пропустите сцену до и после маркера и сравните выплаты."},
	{"audio", "mix", "mixer.send", "Walk into the tunnel", "Войти в тоннель", "Move right from the transmitter. Listen for the echo, then apply the pause mix.", "Перейдите вправо от передатчика. Послушайте эхо и примените снимок микшера для паузы."},
	{"audio", "music", "audio.score", "From watch to alarm", "От дежурства к тревоге", "Bring in the beacon. Switch to the alarm and watch the sample counter cross the bar line.", "Добавьте маяк. Перейдите к тревоге и следите за счётчиком отсчётов на границе такта."},
	{"aego/video", "video", "cue.video", "Review the blackout", "Просмотреть запись аварии", "Seek through the flare. Change the language and compare speech with the caption.", "Найдите вспышку. Измените язык и сравните речь с субтитрами."},
	{"aego/video", "record", "view.recording", "Record the security feed", "Записать сигнал камеры", "Save a frame or three seconds of picture and sound. Compare exports with and without the status bar.", "Сохраните кадр или три секунды видео со звуком. Сравните записи с индикатором и без него."},
}

func (b *builder) storyLessons(c *strings.Builder, page, root string) {
	ex, ok := b.examples[storyID]
	if !ok || !b.opt.Playground {
		return
	}
	tr := func(en, ru string) string {
		if b.lang == "ru" {
			return ru
		}
		return en
	}
	for _, l := range stories {
		if l.page != page {
			continue
		}
		icon := func(name string) string { return b.icon(root, name, "") }
		button := func(id, name, label string) {
			fmt.Fprintf(c, `<button type="button" data-op="%s">%s<span>%s</span></button>`, id, icon(name), esc(label))
		}
		fmt.Fprintf(c, `<section class="story" id="try-%s" data-lesson="%s" data-sha="%s" data-bytes="%d" data-phase="idle"><h3>%s%s</h3><p>%s</p>`, l.id, l.id, ex.Digest, ex.Size, icon(l.icon), tr(l.en, l.ru), tr(l.hint, l.how))
		button("start", "play.start", tr("Try it", "Попробовать"))
		fmt.Fprintf(c, ` <small class="story-cost">%s %.1f MiB%s</small>`, tr("Project", "Проект"), float64(ex.Size)/(1<<20), tr(" + on-demand player", " + проигрыватель по запросу"))
		c.WriteString(`<div class="story-inside" hidden><div class="story-work"><div class="story-view"><canvas width="640" height="360" role="img" aria-label="` + tr(l.en, l.ru) + `"></canvas><div class="story-line" dir="auto"></div></div><div class="story-fields"></div></div><output class="story-values"></output><div class="story-controls">`)
		if l.id != "dialogue" && l.id != "sequence" {
			button("sound", "cat.audio", tr("Enable sound", "Включить звук"))
			button("play", "play.start", tr("Play", "Воспроизвести"))
		}
		if l.id == "record" {
			button("png", "view.capture", tr("Save PNG", "Сохранить PNG"))
			button("capture", "anim.record", tr("Record 3 s", "Записать 3 с"))
		}
		button("reset", "ui.reset", b.tr("Reset"))
		c.WriteString(`</div></div><div class="story-status" role="status"></div><details><summary>` + tr("Project and downloads", "Проект и загрузки") + `</summary><div class="story-controls">`)
		fmt.Fprintf(c, `<a href="%s">%s%s</a><a data-original href="%s" download="last-signal.zip">%s%s</a>`, esc(ex.Link), icon("file.open"), b.tr("Open original in Aego"), esc(root+ex.Archive), icon("file.save"), b.tr("Download original project"))
		button("archive", "file.save", b.tr("Download current project"))
		button("scene", "file.save", b.tr("Download scene only"))
		c.WriteString(`</div><small>` + tr("For the scene alone, replace scenes/main.aescene in the project. Linked document changes require the current project.", "Чтобы открыть одну сцену, замените scenes/main.aescene в проекте. Для правок связанных документов скачайте текущий проект.") + `</small></details></section>`)
	}
}
