//go:build !js

package render

func (*ViewFrame) drawCanvas() bool { return false }
