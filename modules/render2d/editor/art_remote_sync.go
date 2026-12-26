package editor

import (
	"fmt"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/core/mathx"
	art "go.akarpov.ru/aego/modules/art/document"
)

var remoteToolByIndex = map[int]string{
	0: "pencil",
	1: "eraser",
	2: "fill",
	3: "line",
	4: "rectangle",
	5: "ellipse",
	6: "gradient",
	9: "eyedropper",
}

var remoteIndexByTool = map[string]int{
	"pencil":     0,
	"eraser":     1,
	"fill":       2,
	"line":       3,
	"rectangle":  4,
	"ellipse":    5,
	"gradient":   6,
	"eyedropper": 9,
}

func formatArtColorHex(c art.Color) string {
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}

func parseHexToMathxColor(hex string) (mathx.Color, bool) {
	s := strings.TrimPrefix(strings.TrimSpace(hex), "#")
	if len(s) != 6 {
		return mathx.Color{}, false
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return mathx.Color{}, false
	}
	r := uint8((v >> 16) & 0xff)
	g := uint8((v >> 8) & 0xff)
	b := uint8(v & 0xff)
	return artPickerColor(art.Color{R: r, G: g, B: b, A: 255}), true
}

// RemoteToolState exposes the active tool, colors, and brush flags for Remote Art Studio sync.
func (p *artPanel) RemoteToolState() (tool, primary, secondary string, size int, round, filled, pixelPerfect, mirrorX, mirrorY, onion bool) {
	if p == nil || p.view == nil {
		return
	}
	v := p.view
	tool = remoteToolByIndex[v.tool]
	if tool == "" {
		tool = "pencil"
	}
	primary = formatArtColorHex(artColorBytes(v.color))
	secondary = formatArtColorHex(artColorBytes(v.background))
	size = int(v.size)
	if size < 1 {
		size = 1
	}
	return tool, primary, secondary, size, v.round, v.filled, v.perfect, v.mirrorX, v.mirrorY, v.onion
}

// ApplyRemoteToolState applies tool, color, and brush changes sent from a Remote Art Studio client.
func (p *artPanel) ApplyRemoteToolState(tool, primary, secondary string, size int, round, filled, pixelPerfect, mirrorX, mirrorY, onion bool) bool {
	if p == nil || p.view == nil {
		return false
	}
	v := p.view
	if idx, ok := remoteIndexByTool[tool]; ok && v.tool != idx {
		v.chooseTool(idx)
	}
	if c, ok := parseHexToMathxColor(primary); ok {
		if artColorBytes(v.color) != artColorBytes(c) {
			v.color = c
			v.pickerReady = false
		}
	}
	if c, ok := parseHexToMathxColor(secondary); ok {
		if artColorBytes(v.background) != artColorBytes(c) {
			v.background = c
		}
	}
	if size >= 1 && size <= 64 {
		v.size = float64(size)
	}
	v.round = round
	v.filled = filled
	v.perfect = pixelPerfect
	v.mirrorX = mirrorX
	v.mirrorY = mirrorY
	if v.onion != onion {
		v.onion = onion
		v.refresh = true
	}
	return true
}
