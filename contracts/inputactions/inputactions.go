package inputactions

const Kind = "inputactions"

type Action struct {
	Name        string
	Type        string
	Bindings    []string
	Interaction string
	Time        float32
	Buffer      float32
	Deadzone    float32
}

type Context struct {
	Name     string
	Priority int
	Consume  bool
	Release  bool
	Actions  []string
	Default  bool
}

type Set struct {
	Actions  []Action
	Contexts []Context
}

const ReaderID = "inputactions.reader"

// GlyphSource resolves the active device and binding at the time a prompt is shown.
type GlyphSource interface{ GlyphP(int, string) string }

type Reader interface {
	Has(action string) bool
	Pressed(action string) bool
}
