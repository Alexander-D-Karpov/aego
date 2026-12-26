package gameui

import (
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/locales"
	"go.akarpov.ru/aego/script/bind"
)

func installLanguage(m *bind.Module) {
	bind.Func5(m, "TypeLine", func(c *bind.Ctx, key string, label ElementRef, raw string, rate, player int64) int64 {
		var args locales.Args
		if raw != "" {
			parsed, err := locales.ParseArgs(raw)
			if err != nil {
				c.Fail(err.Error())
				return -1
			}
			args = parsed
		}
		duration, err := Of(c.World).TypeLine(key, label, args, rate, player)
		if err != nil {
			c.Fail(err.Error())
			return -1
		}
		return duration
	}, bind.Params("key", "label", "arguments", "rate", "player"), bind.Doc("TypeLine prepares a translated label with pauses, speed, emphasis and action hints. Pass empty arguments or FormatText JSON. The rate is 0–240 graphemes per second, with 0 revealing everything. Returns the duration in microseconds."))
	bind.Func2(m, "LineTime", func(c *bind.Ctx, label ElementRef, elapsed int64) bool {
		return Of(c.World).LineTime(label, elapsed)
	}, bind.Params("label", "elapsed"), bind.Doc("LineTime seeks a prepared label to an absolute time in microseconds. Returns true once all text is visible."))
	bind.Func2(m, "PreviewLanguage", func(c *bind.Ctx, expansion int64, rtl bool) bool {
		return expansion >= 0 && expansion <= 100 && Of(c.World).PreviewLanguage(int(expansion), rtl) == nil
	}, bind.Params("expansion", "rtl"), bind.Doc("PreviewLanguage stretches translated literals by 0–100 percent and can mirror layout. Pass 0 and false to restore the active language."))
	bind.Func0(m, "Language", func(c *bind.Ctx) string { return Of(c.World).Language() }, bind.Doc("Language returns the active project tag after fallback, or an empty string without a catalog."))
	bind.Func1(m, "SetLanguage", func(c *bind.Ctx, tag string) bool { return Of(c.World).SetLanguage(tag) == nil }, bind.Params("tag"), bind.Doc("SetLanguage selects a language or auto for this world. Use the language setting to persist the choice."))
	bind.Func1(m, "Translate", func(c *bind.Ctx, key string) string { return Of(c.World).Translate(key, nil).Text }, bind.Params("key"), bind.Doc("Translate resolves domain.name or domain.name@context. Missing translations show the key in brackets."))
	bind.Func3(m, "CountText", func(c *bind.Ctx, key, name string, n int64) string {
		return Of(c.World).Translate(key, locales.Args{name: locales.Int(n)}).Text
	}, bind.Params("key", "name", "value"), bind.Doc("CountText selects a grammatical form for an exact integer and substitutes the named count."))
	bind.Func3(m, "DecimalText", func(c *bind.Ctx, key, name, value string) string {
		return Of(c.World).Translate(key, locales.Args{name: locales.Decimal(value)}).Text
	}, bind.Params("key", "name", "value"), bind.Doc("DecimalText preserves each typed decimal place in a number such as 1.0. Use a dot for input."))
	bind.Func3(m, "NamedText", func(c *bind.Ctx, key, name, value string) string {
		return Of(c.World).Translate(key, locales.Args{name: locales.Text(value)}).Text
	}, bind.Params("key", "name", "value"), bind.Doc("NamedText substitutes one named string literally. Braces inside the value never expand."))
	bind.Func2(m, "FormatText", func(c *bind.Ctx, key, data string) string {
		args, err := locales.ParseArgs(data)
		if err != nil {
			c.Fail(err.Error())
			return ""
		}
		return Of(c.World).Translate(key, args).Text
	}, bind.Params("key", "arguments"), bind.Doc("FormatText formats multiple named arguments encoded as a JSON object. Each value supplies Type and Text strings, including exact int64 values."))
	bind.Func1(m, "LocalizedAsset", func(c *bind.Ctx, base string) string {
		id, err := ids.ParseAssetID(base)
		if err != nil {
			c.Fail(err.Error())
			return ""
		}
		found := Of(c.World).Media(id)
		if found.IsZero() {
			return ""
		}
		return found.String()
	}, bind.Params("id"), bind.Doc("LocalizedAsset resolves a texture or voice asset ID in the current language. An unavailable optional voice returns an empty string."))
}
