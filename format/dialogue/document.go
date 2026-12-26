// Package dialogue validates authored graphs and resolves stable references for execution.
package dialogue

import (
	"crypto/sha256"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/captions"
)

const (
	Version     = 1
	MaxSource   = 4 << 20
	MaxArtifact = 8 << 20
	MaxNodes    = 8192
	MaxEdges    = 32768
	MaxOptions  = 64
)

type Source interface {
	Dialogue(ids.AssetID) ([]byte, bool)
}

type Graph struct {
	presenter Presenter
	speakers  map[string]speaker
	variables []variable
	vars      map[string]int
	warnings  []string
	nodes     []node
	index     map[string]int
	entries   map[string]int
	screen    ids.AssetID
	revision  [32]byte
	logic     [32]byte
}

type node struct {
	sequence                                           ids.AssetID
	expressions                                        []Expression
	takes                                              []Take
	captions                                           *captions.Track
	speaker, emotion                                   string
	sample                                             int
	output                                             int
	slot                                               int
	value                                              operand
	guard                                              condition
	cases                                              []arm
	ticks                                              int64
	timeout                                            edge
	call                                               int
	params                                             []assignment
	id, kind, entry, text, operation, argument, result string
	next, failed                                       edge
	options                                            []option
}

type edge struct {
	id     string
	target int
}

type option struct {
	visible, enabled condition
	reason           string
	id, text         string
	once             bool
	next             edge
}

// LogicRevision excludes labels, translation keys, screen selection and the display order of answers.
func (g *Graph) LogicRevision() [32]byte { return g.logic }

func logicRevision(n *aetext.Node) [32]byte {
	model := n.Clone()
	model.RemoveField("screen")
	model.RemoveField("presenter")
	model.RemoveField("speakers")
	byID := func(a, b *aetext.Node) int { return strings.Compare(identity(a), identity(b)) }
	sortFields := func(b *aetext.Node) {
		slices.SortFunc(b.Fields, func(a, c aetext.Field) int { return strings.Compare(a.Name, c.Name) })
	}
	slices.SortFunc(model.Blocks, byID)
	for _, node := range model.Blocks {
		node.RemoveField("text")
		node.RemoveField("speaker")
		node.RemoveField("emotion")
		node.RemoveField("expressions")
		node.RemoveField("captions")
		node.RemoveField("takes")
		if node.Head == "entry" {
			node.RemoveField("name")
		}
		sortFields(node)
		slices.SortFunc(node.Blocks, byID)
		for _, o := range node.Blocks {
			o.RemoveField("text")
			o.RemoveField("reason")
			sortFields(o)
		}
	}
	return sha256.Sum256(aetext.EncodeAESC(model))
}

func (g *Graph) Revision() [32]byte  { return g.revision }
func (g *Graph) Screen() ids.AssetID { return g.screen }

type Document struct {
	source   *aetext.Node
	prepared []byte
	graph    *Graph
}

func (d *Document) Source() *aetext.Node { return d.source.Clone() }
func (d *Document) Text() []byte         { return aetext.Write(d.source) }
func (d *Document) Binary() []byte       { return slices.Clone(d.prepared) }
func (d *Document) Graph() *Graph        { return d.graph }

func Parse(data []byte, name string) (*Document, error) {
	if len(data) > MaxSource || !utf8.Valid(data) {
		return nil, fmt.Errorf("%s: invalid UTF-8 or dialogue exceeds %d bytes", name, MaxSource)
	}
	n, err := aetext.ParseLimited(data, name, aetext.Limits{MaxItems: 196608, MaxDepth: 24})
	if err != nil {
		return nil, err
	}
	g, err := compile(n, name, true)
	if err != nil {
		return nil, err
	}
	prepared := n.Clone()
	prepared.Label = ""
	for _, b := range prepared.Blocks {
		b.Label = ""
		b.RemoveField("position")
		b.RemoveField("note")
		b.RemoveField("frame")
	}
	slices.SortFunc(prepared.Blocks, func(a, b *aetext.Node) int { return strings.Compare(identity(a), identity(b)) })
	blob := aetext.EncodeAESC(prepared)
	if len(blob) > MaxArtifact {
		return nil, fmt.Errorf("%s: dialogue exceeds %d prepared bytes", name, MaxArtifact)
	}
	g.revision = sha256.Sum256(blob)
	g.logic = logicRevision(prepared)
	return &Document{n, blob, g}, nil
}

func Decode(blob []byte, name string) (*Graph, error) {
	if len(blob) > MaxArtifact {
		return nil, fmt.Errorf("%s: dialogue exceeds %d prepared bytes", name, MaxArtifact)
	}
	n, err := aetext.DecodeAESC(blob, name)
	if err != nil {
		return nil, err
	}
	g, err := compile(n, name, false)
	if err != nil {
		return nil, err
	}
	g.revision = sha256.Sum256(blob)
	g.logic = logicRevision(n)
	return g, nil
}

func identity(n *aetext.Node) string {
	id, _ := n.Attr("id")
	if id.Kind == aetext.VString {
		return id.Str
	}
	return ""
}

func validID(s string) bool {
	if len(s) == 0 || len(s) > 96 {
		return false
	}
	for _, c := range s {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c == '.' {
			continue
		}
		return false
	}
	return true
}

func checkFields(n *aetext.Node, layout bool, allowed ...string) error {
	seen := make(map[string]bool)
	for _, f := range n.Fields {
		if seen[f.Name] {
			return fmt.Errorf("duplicate field %q", f.Name)
		}
		seen[f.Name] = true
		if layout && (f.Name == "note" || f.Name == "frame") {
			limit := 1024
			if f.Name == "frame" {
				limit = 96
			}
			if f.Value.Kind != aetext.VString || len(f.Value.Str) > limit || !utf8.ValidString(f.Value.Str) {
				return fmt.Errorf("expected %s up to %d bytes", f.Name, limit)
			}
		} else if layout && f.Name == "position" {
			v := f.Value
			if v.Kind != aetext.VList || len(v.List) != 2 {
				return fmt.Errorf("position needs two coordinates")
			}
			for _, x := range v.List {
				if (x.Kind != aetext.VFloat && x.Kind != aetext.VInt) || !(math.Abs(x.AsFloat()) <= 1<<23) {
					return fmt.Errorf("invalid position")
				}
			}
		} else if !slices.Contains(allowed, f.Name) {
			return fmt.Errorf("unknown %s field %q", n.Head, f.Name)
		}
	}
	return nil
}

func stringField(n *aetext.Node, name string) string {
	v, _ := n.Field(name)
	if v.Kind != aetext.VString || !utf8.ValidString(v.Str) {
		return ""
	}
	return v.Str
}

type compiler struct {
	conditions int
	graph      *Graph
	used       map[string]bool
	edges      int
	layout     bool
}

func (c *compiler) reserve(id string) error {
	if !validID(id) {
		return fmt.Errorf("expected an ID with 1 to 96 letters, digits, dots, underscores or hyphens")
	}
	if c.used[id] {
		return fmt.Errorf("duplicate ID %q", id)
	}
	c.used[id] = true
	return nil
}

func compile(n *aetext.Node, name string, layout bool) (*Graph, error) {
	v, _ := n.Attr("version")
	if n.Head != "dialogue" || len(n.Attrs) != 1 || v.Kind != aetext.VInt || v.Int != Version {
		return nil, fmt.Errorf("%s: expected dialogue version=%d", name, Version)
	}
	if len(n.Blocks) == 0 || len(n.Blocks) > MaxNodes {
		return nil, fmt.Errorf("%s: expected 1..%d dialogue nodes", name, MaxNodes)
	}
	if err := checkFields(n, false, "screen", "variables", "speakers", "presenter"); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	g := &Graph{nodes: make([]node, len(n.Blocks)), entries: make(map[string]int), index: make(map[string]int, len(n.Blocks))}
	if err := g.cast(n); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if err := g.declarations(n); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if ref, ok := n.Field("screen"); ok {
		id, err := ids.ParseAssetID(ref.Str)
		if ref.Kind != aetext.VAsset || err != nil || id.IsZero() {
			return nil, fmt.Errorf("%s: expected a UI screen asset", name)
		}
		g.screen = id
	}
	c := compiler{graph: g, used: make(map[string]bool), layout: layout}
	for i, b := range n.Blocks {
		id := identity(b)
		if len(b.Attrs) != 1 {
			return nil, fmt.Errorf("%s:%d: %s needs one id attribute", name, b.Pos.Line, b.Head)
		}
		if err := c.reserve(id); err != nil {
			return nil, fmt.Errorf("%s:%d: %s: %w", name, b.Pos.Line, b.Head, err)
		}
		g.index[id] = i
		g.nodes[i] = node{id: id, kind: b.Head, output: -1, sample: -1}
	}
	for i, b := range n.Blocks {
		if err := c.node(i, b); err != nil {
			return nil, fmt.Errorf("%s:%d: %s %q: %w", name, b.Pos.Line, b.Head, g.nodes[i].id, err)
		}
	}
	if err := g.readPresenter(n); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if err := g.checkCalls(); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if err := g.checkRoutes(); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return g, nil
}

func (c *compiler) edge(b *aetext.Node, port string, e *edge) error {
	if c.edges >= MaxEdges {
		return fmt.Errorf("more than %d edges", MaxEdges)
	}
	c.edges++
	v, _ := b.Field(port)
	if v.Kind != aetext.VStruct || len(v.Obj) != 2 {
		return fmt.Errorf("%s requires {id=... to=...}", port)
	}
	fields := aetext.Node{Fields: v.Obj}
	id, to := stringField(&fields, "id"), stringField(&fields, "to")
	if err := c.reserve(id); err != nil {
		return fmt.Errorf("%s edge: %w", port, err)
	}
	target, ok := c.graph.index[to]
	if !ok || c.graph.nodes[target].kind == "entry" {
		return fmt.Errorf("%s edge %q has invalid target %q", port, id, to)
	}
	*e = edge{id, target}
	return nil
}

func (c *compiler) node(i int, b *aetext.Node) error {
	n := &c.graph.nodes[i]
	if n.kind != "choice" && n.kind != "switch" && len(b.Blocks) != 0 {
		return fmt.Errorf("unexpected child node")
	}
	var allowed []string
	switch n.kind {
	case "entry":
		allowed = []string{"name", "next", "returns"}
		if _, ok := b.Field("returns"); ok {
			slot, err := c.graph.slot(stringField(b, "returns"))
			if err != nil {
				return err
			}
			n.output = slot
		}
		n.entry = stringField(b, "name")
		if !validID(n.entry) {
			return fmt.Errorf("missing or invalid entry name")
		}
		if _, exists := c.graph.entries[n.entry]; exists {
			return fmt.Errorf("duplicate entry name %q", n.entry)
		}
		c.graph.entries[n.entry] = i
	case "set", "add", "branch", "switch", "wait", "call", "return":
		return c.instruction(n, b)
	case "jump":
		allowed = []string{"next"}
	case "line":
		allowed = []string{"text", "next", "speaker", "emotion", "expressions", "captions", "takes"}
		track, err := readCues(b)
		if err != nil {
			return err
		}
		n.captions = track
		n.takes, err = readTakes(b)
		if err != nil {
			return err
		}
		if err := c.graph.speaking(n, b); err != nil {
			return err
		}
		if err := c.graph.readExpressions(n, b); err != nil {
			return err
		}
		n.text = stringField(b, "text")
		if !validID(n.text) {
			return fmt.Errorf("expected a localized text key")
		}
	case "choice":
		if err := c.graph.speaking(n, b); err != nil {
			return err
		}
		if err := checkFields(b, c.layout, "fallback", "ticks", "timeout", "speaker", "emotion"); err != nil {
			return err
		}
		if err := c.deadline(n, b); err != nil {
			return err
		}
		if len(b.Blocks) < 1 || len(b.Blocks) > MaxOptions {
			return fmt.Errorf("expected 1..%d ordered options", MaxOptions)
		}
		for _, o := range b.Blocks {
			if o.Head != "option" || len(o.Attrs) != 1 || o.Label != "" || len(o.Blocks) != 0 {
				return fmt.Errorf("expected option with id")
			}
			if err := checkFields(o, false, "text", "once", "next", "visible", "enabled", "reason"); err != nil {
				return err
			}
			opt := option{id: identity(o), text: stringField(o, "text")}
			if err := c.reserve(opt.id); err != nil {
				return fmt.Errorf("option: %w", err)
			}
			if !validID(opt.text) {
				return fmt.Errorf("option %s needs a text key", opt.id)
			}
			if err := c.guard(o, &opt); err != nil {
				return fmt.Errorf("option %q: %w", opt.id, err)
			}
			if once, ok := o.Field("once"); ok {
				if once.Kind != aetext.VBool {
					return fmt.Errorf("option %s needs a boolean once", opt.id)
				}
				opt.once = once.Bool
			}
			if err := c.edge(o, "next", &opt.next); err != nil {
				return fmt.Errorf("option %s: %w", opt.id, err)
			}
			n.options = append(n.options, opt)
		}
		return c.edge(b, "fallback", &n.next)
	case "action":
		allowed = []string{"command", "argument", "next", "failed", "ticks", "timeout", "sequence"}
		if ref, ok := b.Field("sequence"); ok {
			id, err := ids.ParseAssetID(ref.Str)
			if err != nil || ref.Kind != aetext.VAsset || id.IsZero() {
				return fmt.Errorf("expected a sequence asset")
			}
			n.sequence = id
		}
		if err := c.deadline(n, b); err != nil {
			return err
		}
		n.operation = stringField(b, "command")
		if !validID(n.operation) {
			return fmt.Errorf("invalid command")
		}
		if _, ok := b.Field("argument"); ok {
			n.argument = stringField(b, "argument")
			if !validID(n.argument) {
				return fmt.Errorf("invalid command argument")
			}
		}
		if err := c.edge(b, "failed", &n.failed); err != nil {
			return err
		}
	case "end":
		if _, ok := b.Field("value"); ok {
			slot, err := c.graph.slot(stringField(b, "value"))
			if err != nil {
				return err
			}
			n.output = slot
		}
		n.result = stringField(b, "result")
		if !validID(n.result) {
			return fmt.Errorf("expected a result ID")
		}
		return checkFields(b, c.layout, "result", "value")
	default:
		return fmt.Errorf("unknown node type")
	}
	if err := checkFields(b, c.layout, allowed...); err != nil {
		return err
	}
	return c.edge(b, "next", &n.next)
}
