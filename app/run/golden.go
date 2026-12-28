package run

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/modules/gameui"
)

// Coordinates refer to pixels of the presented frame, with the origin at the top left.
type PixelRegion struct{ X, Y, Width, Height int }
type GoldenRule struct {
	Channel                uint8
	ChangedPPM             int
	Reason                 string
	Region, Mask, Critical *PixelRegion
}
type FrameIdentity struct {
	Scene, Scenario, Capture, Seed                      string
	Frame, Step, Width, Height                          int
	Tick                                                uint64 `json:",string"`
	Density                                             float32
	Platform, Backend, Color, Language, Version, Inputs string
}
type GoldenResult struct {
	Frame                                FrameIdentity
	Actual, Expected, Diff, Review       string
	Compared, Changed, Ignored, Critical int
	MaxDelta                             uint8
	Accepted                             bool
}

func (r *PixelRegion) rect(bounds image.Rectangle) (image.Rectangle, error) {
	if r == nil {
		return image.Rectangle{}, nil
	}
	if r.X < 0 || r.Y < 0 || r.Width <= 0 || r.Height <= 0 || r.X > bounds.Max.X-r.Width || r.Y > bounds.Max.Y-r.Height {
		return image.Rectangle{}, errors.New("region outside the captured frame")
	}
	return image.Rect(r.X, r.Y, r.X+r.Width, r.Y+r.Height), nil
}

func (g *GoldenRule) validate(bounds image.Rectangle) (image.Rectangle, image.Rectangle, image.Rectangle, error) {
	area, err := g.Region.rect(bounds)
	if g.Region == nil {
		area = bounds
	}
	mask, e1 := g.Mask.rect(bounds)
	critical, e2 := g.Critical.rect(bounds)
	var why error
	switch {
	case err != nil || e1 != nil || e2 != nil || !mask.In(area) || !critical.In(area):
		why = errors.New("golden regions must be inside the compared pixels")
	case mask.Overlaps(critical) || int64(mask.Dx())*int64(mask.Dy())*20 > int64(area.Dx())*int64(area.Dy()):
		why = errors.New("mask must avoid critical pixels and cover at most 5 percent")
	case g.ChangedPPM < 0 || g.ChangedPPM > 100000 || g.Channel == 255:
		why = errors.New("expected channel tolerance below 255 and at most 100000 changed ppm")
	case (g.Mask != nil || g.Region != nil || g.Channel != 0 || g.ChangedPPM != 0) && strings.TrimSpace(g.Reason) == "":
		why = errors.New("explain the golden tolerance, mask or region")
	}
	return area, mask, critical, why
}

func (g *GoldenRule) compare(result *GoldenResult, actual *image.RGBA, expected image.Image) (*image.RGBA, error) {
	if actual.Bounds() != expected.Bounds() {
		return nil, errors.New("golden dimensions differ")
	}
	area, mask, critical, err := g.validate(actual.Bounds())
	if err != nil {
		return nil, err
	}
	diff := image.NewRGBA(actual.Bounds())
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			at := image.Pt(x, y)
			if at.In(mask) {
				result.Ignored++
				continue
			}
			a := actual.RGBAAt(x, y)
			b := color.RGBAModel.Convert(expected.At(x, y)).(color.RGBA)
			delta := max(distance(a.R, b.R), distance(a.G, b.G), distance(a.B, b.B), distance(a.A, b.A))
			result.Compared++
			result.MaxDelta = max(result.MaxDelta, delta)
			if delta == 0 {
				continue
			}
			if at.In(critical) {
				result.Critical++
			}
			if delta > g.Channel || at.In(critical) {
				result.Changed++
				diff.SetRGBA(x, y, color.RGBA{255, 58, 42, 255})
			} else {
				diff.SetRGBA(x, y, color.RGBA{240, 176, 30, 255})
			}
		}
	}
	if result.Critical != 0 || int64(result.Changed)*1000000 > int64(result.Compared)*int64(g.ChangedPPM) {
		return diff, fmt.Errorf("golden mismatch: %d/%d pixels, %d critical, maximum channel delta %d", result.Changed, result.Compared, result.Critical, result.MaxDelta)
	}
	return nil, nil
}

func distance(a, b uint8) uint8 { return max(a, b) - min(a, b) }

func (d *scenarioDriver) frameID(s ScenarioStep) FrameIdentity {
	a, r := d.a, d.r
	caps := a.Engine.Caps()
	identity := FrameIdentity{
		Scene: a.SceneID().String(), Scenario: r.ID, Capture: s.Capture, Seed: r.Seed,
		Frame: r.Frames, Step: r.Step, Tick: r.Tick, Width: d.image.Rect.Dx(), Height: d.image.Rect.Dy(),
		Platform: runtime.GOOS + "/" + runtime.GOARCH, Backend: caps.Renderer + "/" + caps.Version, Density: a.Engine.Metrics().Density(),
		Color: "RGBA8 opaque backbuffer", Version: engine.Version,
	}
	if host := gameui.Of(a.Engine.MainWorld()); host != nil {
		identity.Language = host.Language()
	}
	h := sha256.New()
	enc := json.NewEncoder(h)
	enc.Encode(a.Project.Encode())
	enc.Encode(a.prog.Hashes)
	for _, step := range d.steps[:r.Step] {
		step.Golden = nil
		enc.Encode(step)
	}
	for _, asset := range a.Pipeline.Assets() {
		if entry, ok := a.Pipeline.Entry(asset.ID); ok {
			enc.Encode(entry.ID)
			enc.Encode(entry.Artifacts)
		}
	}
	identity.Inputs = hex.EncodeToString(h.Sum(nil))
	return identity
}

func readExpected(root *os.Root, name string, size image.Point) (image.Image, error) {
	info, err := root.Stat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 64<<20 {
		return nil, errors.New("expected a PNG up to 64 MiB")
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, (64<<20)+1))
	if err != nil {
		return nil, err
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || size != image.Pt(cfg.Width, cfg.Height) {
		return nil, errors.New("invalid golden PNG or dimensions")
	}
	return png.Decode(bytes.NewReader(data))
}

func saveExpected(root *os.Root, name string, data []byte) error {
	if os.Getenv("CI") != "" || os.Getenv("GITHUB_ACTIONS") != "" || os.Getenv("GITEA_ACTIONS") != "" {
		return errors.New("cannot accept a golden in CI")
	}
	if err := root.MkdirAll(filepath.Dir(name), 0755); err != nil {
		return err
	}
	tmp := name + ".new"
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return root.Rename(tmp, name)
}

func (d *scenarioDriver) checkGolden(s ScenarioStep, actual string) error {
	id := d.frameID(s)
	desc, err := json.Marshal(id)
	if err != nil {
		return err
	}
	key := sha256.Sum256(desc)
	name := filepath.Join("tests", "golden", id.Scenario, id.Capture+"-"+hex.EncodeToString(key[:])+".png")
	var buf bytes.Buffer
	if err := png.Encode(&buf, d.image); err != nil {
		return err
	}
	h := sha256.New()
	h.Write(desc)
	h.Write(buf.Bytes())
	r := d.r
	r.Goldens = append(r.Goldens, GoldenResult{Frame: id, Actual: actual, Expected: filepath.ToSlash(name), Review: hex.EncodeToString(h.Sum(nil))})
	result := &r.Goldens[len(r.Goldens)-1]
	if _, _, _, err := s.Golden.validate(d.image.Bounds()); err != nil {
		return err
	}
	root, err := os.OpenRoot(d.a.Project.Root)
	if err != nil {
		return err
	}
	defer root.Close()
	expected, err := readExpected(root, name, d.image.Bounds().Size())
	if err == nil {
		var diff *image.RGBA
		diff, err = s.Golden.compare(result, d.image, expected)
		if diff != nil {
			shot := takeShot(d.a.Project.Root, id.Scenario+"-"+id.Capture+"-diff", r.Frames, 0, diff, nil)
			if shot.Error != "" {
				return fmt.Errorf("%w, saving diff: %s", err, shot.Error)
			}
			result.Diff = shot.Path
		}
	}
	if d.accept == result.Review {
		if err := saveExpected(root, name, buf.Bytes()); err != nil {
			return err
		}
		result.Accepted = true
		d.accept = ""
		return nil
	}
	return err
}
