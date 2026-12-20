package accessibility

const DialogueCaptions = "assist.dialogueCaptions"

// Caption is a localized snapshot for one output and one title-safe region.
type Caption struct {
	ID, Key, SpeakerKey, Alignment string
	Sound                          bool
	Priority                       int
}

// CaptionSource is read during presentation, including while paused or after a seek.
type CaptionSource interface {
	HasCaptions() bool
	CurrentCaption(player int, top bool) (Caption, bool)
}
