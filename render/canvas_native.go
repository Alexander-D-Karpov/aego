//go:build !js

package render

type canvasTints struct{}

func (*ViewFrame) drawCanvas() bool { return false }
