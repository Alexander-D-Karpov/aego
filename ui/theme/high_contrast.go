package theme

import "go.akarpov.ru/aego/core/mathx"

// HighContrast keeps editor geometry and the viewport unchanged during a theme switch.
func HighContrast() Theme {
	t := Editor()
	rgb := mathx.ColorRGB8
	t.Background = rgb(5, 7, 9)
	t.Panel = rgb(10, 13, 16)
	t.PanelAlt, t.Header = rgb(20, 24, 29), t.Background
	t.CardBg, t.CardHeader = t.PanelAlt, t.Header
	t.Text, t.TextDim = mathx.White, rgb(217, 225, 236)
	t.TextDisabled = rgb(159, 173, 192)
	t.Unit, t.Badge = t.TextDim, rgb(35, 48, 64)
	t.Widget = rgb(23, 29, 36)
	t.WidgetHot, t.WidgetDown = rgb(46, 58, 76), t.Panel
	t.Accent = rgb(255, 172, 95)
	t.Selection, t.SelectionDim = rgb(13, 79, 144), rgb(16, 48, 80)
	t.Border, t.Separator = rgb(133, 151, 171), rgb(96, 113, 131)
	t.Tab, t.TabHot, t.TabActive = t.Panel, t.WidgetHot, t.SelectionDim
	t.BarBg, t.BarBorder = t.Panel, t.Border
	t.ButtonHover, t.ButtonActive = t.WidgetHot, t.Selection
	t.Error, t.Warn = rgb(250, 84, 83), rgb(255, 215, 107)
	t.Ok = rgb(130, 224, 153)
	c := &t.Code
	c.Background, c.GutterBg = t.Background, t.PanelAlt
	c.Plain, c.Local = t.Text, t.Text
	c.Comment, c.LineNo = rgb(170, 190, 210), t.TextDim
	c.LineNoActive = t.Warn
	c.CurrentLine, c.CurrentBlock = t.SelectionDim, t.Panel
	c.Guide, c.IndentGuide, c.IndentGuideActive = t.Border, t.Separator, t.TextDim
	for _, token := range []*mathx.Color{&c.Keyword, &c.Type, &c.BuiltinType, &c.Method, &c.Function, &c.Field, &c.Property,
		&c.Script, &c.Namespace, &c.Error, &c.Operator, &c.Punctuation, &c.Const, &c.EnumMember, &c.Number} {
		*token = Mix(*token, t.Text, .26)
	}
	return t
}
