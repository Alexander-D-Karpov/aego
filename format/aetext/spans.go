package aetext

// Span is a half-open byte interval in the original source. Body starts at a value or opening brace.
type Span struct{ Start, Body, End int }

// ParseSource indexes assignments and objects without inflating nodes used by the runtime.
func ParseSource(src []byte, name string, limits Limits) (*Node, map[Pos]Span, error) {
	spans := make(map[Pos]Span)
	p := parser{lex: newLexer(src, name), limits: limits, spans: spans}
	doc, err := p.parse()
	return doc, spans, err
}
