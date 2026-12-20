package accessibility

const LineService = "assist.lines"

// LineReader routes complete sentences through the same reader as focused controls.
type LineReader interface {
	ReadLine(player int, language, text string) bool
	EndLine(player int)
}

type DialogueVoice interface {
	Voiced(player int) bool
}
