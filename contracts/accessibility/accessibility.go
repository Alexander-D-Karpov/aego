// Package accessibility describes portable player preferences and the optional world speech service.
package accessibility

const (
	SpeechService = "assist.speech"
	ProfileKind   = "assist.preferences"
	ScaleKind     = "assist.scale"
)

type Preferences struct {
	TextScale, HighContrast, Motion, Flash, Subtitles, Sounds, Speaker, Size, Ink, Background, Opacity, Alignment, Lines string
}

type Announcement struct {
	Language, Text, Reason string
	Player                 int
}

// Speech is a world-owned adapter. Speak must enqueue without blocking the simulation.
type Speech interface {
	Speak(Announcement)
	Stop()
}
