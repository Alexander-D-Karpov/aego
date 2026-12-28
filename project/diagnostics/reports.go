package diagnostics

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"sort"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/format/aetext"
)

type CrashReport struct {
	Process                                       int    `json:"-"`
	Recording                                     string `json:"-"`
	ID, Revision                                  string
	Sections                                      []string
	Dir, Kind, Where, Time, Message, Code, Engine string
	Path                                          string
	Line                                          int
	Frames                                        []CrashFrame
	Omitted                                       []string
	Repetitions                                   int
	Partial                                       bool
}
type CrashFrame struct {
	Path, Function string
	Line, Column   int
	Source         [32]byte
}

func reportData(dir *os.Root, file string, limit int64) ([]byte, error) {
	info, err := dir.Lstat(file)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("invalid crash section")
	}
	f, err := dir.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !os.SameFile(info, st) || !st.Mode().IsRegular() {
		return nil, errors.New("report changed while reading")
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err == nil && (int64(len(data)) > limit || int64(len(data)) != st.Size()) {
		return nil, errors.New("invalid crash section size")
	}
	return data, err
}

func CrashReports(root string) []CrashReport {
	base, err := openBase(root)
	if err != nil {
		return nil
	}
	defer base.Close()
	f, err := base.Open(".")
	if err != nil {
		return nil
	}
	defer f.Close()
	entries, _ := f.ReadDir(4096)
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() > entries[j].Name() })
	var out []CrashReport
	counts := map[[4]string]int{}
	key := func(r CrashReport) [4]string {
		return [4]string{r.Kind, r.Engine, r.Code, r.Where + "\n" + r.Path + ":" + strconv.Itoa(r.Line)}
	}
	for _, e := range entries {
		if len(out) == 128 {
			break
		}
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		d, err := base.OpenRoot(e.Name())
		if err != nil {
			continue
		}
		r := readCrash(d, e.Name())
		d.Close()
		out = append(out, r)
		counts[key(r)]++
	}
	for i := range out {
		out[i].Repetitions = counts[key(out[i])]
	}
	return out
}

func readCrash(d *os.Root, name string) CrashReport {
	r := CrashReport{ID: fmt.Sprintf("%x", sha256.Sum256([]byte(d.Name()))), Dir: d.Name(), Time: name, Partial: true}
	hash := sha256.New()
	hash.Write([]byte(r.ID))
	read := func(file string, limit int64) ([]byte, error) {
		b, err := reportData(d, file, limit)
		if err == nil {
			fmt.Fprintf(hash, "%s:%d:", file, len(b))
			hash.Write(b)
		}
		return b, err
	}
	if data, err := read("info.aetext", 64<<10); err == nil {
		if doc, err := aetext.Parse(data, "info.aetext"); err == nil && doc.Head == "crash" {
			for _, f := range doc.Fields {
				switch f.Name {
				case "kind":
					r.Kind = f.Value.Str
				case "pid":
					if pid, err := strconv.ParseUint(f.Value.Str, 10, 31); err == nil {
						r.Process = int(pid)
					}
				case "recording":
					if id := f.Value.Str; len(id) == 64 && strings.Trim(id, "0123456789abcdef") == "" {
						r.Recording = id
					} else {
						r.Omitted = append(r.Omitted, "recording")
					}
				case "where":
					r.Where = f.Value.Str
				case "message":
					r.Message = f.Value.Str
				case "code":
					r.Code = f.Value.Str
				case "engine":
					r.Engine = f.Value.Str
				case "time":
					r.Time = f.Value.Str
				}
			}
			r.Partial = r.Kind == "" || len(r.Omitted) != 0
		}
	}
	if data, err := read("manifest.json", 16<<10); err == nil {
		var m struct {
			Version int
			Omitted []string
		}
		if json.Unmarshal(data, &m) != nil || m.Version != 1 {
			r.Partial = true
		} else {
			r.Omitted = append(r.Omitted, m.Omitted...)
			r.Partial = r.Partial || len(m.Omitted) != 0
		}
	} else if !os.IsNotExist(err) || len(name) > 25 {
		r.Partial = true
	}
	if data, err := read("script.stack", 256<<10); err == nil {
		for line := range strings.Lines(string(data)) {
			if fr, ok := parseCrashFrame(strings.TrimSpace(line)); ok {
				r.Frames = append(r.Frames, fr)
				if len(r.Frames) >= 128 {
					break
				}
			}
		}
		if len(r.Frames) > 0 {
			r.Path, r.Line = r.Frames[0].Path, r.Frames[0].Line
		}
	} else if !os.IsNotExist(err) {
		r.Partial = true
	}
	for _, file := range []string{"events.log", "log.txt", "go.stack", "trace.json", "scene.aescene"} {
		if st, err := d.Lstat(file); err == nil && st.Mode().IsRegular() && st.Size() <= 8<<20 {
			r.Sections = append(r.Sections, file)
			fmt.Fprintf(hash, "%s:%d:%d", file, st.Size(), st.ModTime().UnixNano())
		}
	}
	r.Revision = fmt.Sprintf("%x", hash.Sum(nil))
	return r
}

func parseCrashFrame(text string) (CrashFrame, bool) {
	var fr CrashFrame
	file, tail, ok := strings.Cut(text, ".aes:")
	if !ok {
		return fr, false
	}
	fr.Path = file + ".aes"
	if !fs.ValidPath(fr.Path) || strings.ContainsAny(fr.Path, ":\\\t\r\n") || len(fr.Path) > 1024 {
		return fr, false
	}
	number, details, _ := strings.Cut(tail, " ")
	var err error
	fr.Line, err = strconv.Atoi(number)
	if err != nil || fr.Line <= 0 || fr.Line > 1<<26 {
		return fr, false
	}
	fr.Column = 1
	var extra string
	fr.Function, extra, ok = strings.Cut(details, "\t")
	if ok {
		hash, col, ok := strings.Cut(extra, "\t")
		if !ok || len(hash) != 64 {
			return fr, false
		}
		if _, err := hex.Decode(fr.Source[:], []byte(hash)); err != nil {
			return fr, false
		}
		fr.Column, err = strconv.Atoi(col)
		if err != nil || fr.Column <= 0 || fr.Column > 1<<24 {
			return fr, false
		}
	}
	return fr, true
}
