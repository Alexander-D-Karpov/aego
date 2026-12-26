package agent

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/format/locales"
	"go.akarpov.ru/aego/format/sequence"
)

type rehearsalOutput struct {
	interfaceSource
	Dialogue *dialogueRouteResult `json:"dialogue,omitempty"`
	Sequence *takeComparison      `json:"sequence,omitempty"`
}

func (s *Session) storyRoute(a Args) (*Output, error) {
	ext, err := storyExtension(a)
	if err != nil {
		return nil, err
	}
	v, err := s.interfaceSource(a.Str("file"), ext)
	if err != nil {
		return nil, err
	}
	raw := strings.TrimSpace(a.Str("route"))
	if !strings.HasPrefix(raw, "{") {
		return nil, fmt.Errorf("expected a JSON route object")
	}
	out := rehearsalOutput{interfaceSource: v}
	if ext == storyGraph {
		out.Dialogue, err = s.replayDialogue(v, raw)
	} else {
		out.Sequence, err = s.compareTakes(v, raw)
	}
	if err != nil {
		return nil, err
	}
	return &Output{Value: out}, nil
}

func trialValues(raw map[string]string) ([]aetext.Field, error) {
	var out []aetext.Field
	for _, k := range slices.Sorted(maps.Keys(raw)) {
		v, err := storyLiteral(raw[k])
		if err != nil {
			return nil, fmt.Errorf("%q: %w", k, err)
		}
		out = append(out, aetext.Field{Name: k, Value: v})
	}
	return out, nil
}

type dialogueRouteResult struct {
	Phrases                               map[string]i18n.Result
	CatalogRevision                       string
	Node, Text, Command, Argument, Result string
	Phase                                 dialogue.Phase
	Steps                                 int
	Inspection                            *dialogue.Inspection
	Available                             []dialogue.RouteStep
	Options                               []dialogue.Offer
	Coverage                              dialogue.Report
}

func (s *Session) replayDialogue(v interfaceSource, raw string) (*dialogueRouteResult, error) {
	var args struct {
		Entry, From, Catalog, Language string
		Player, Budget                 int
		Globals, Parameters            map[string]string
		Steps                          []dialogue.RouteStep
	}
	args.Budget = 128
	if err := readStoryRoute(raw, &args); err != nil {
		return nil, err
	}
	if args.Entry == "" && args.From == "" {
		args.Entry = "start"
	}
	globals, err := trialValues(args.Globals)
	if err != nil {
		return nil, err
	}
	params, err := trialValues(args.Parameters)
	if err != nil {
		return nil, err
	}
	d, err := dialogue.Parse(v.data, v.Path)
	if err != nil {
		return nil, err
	}
	if err = s.checkDialogue(v, d); err != nil {
		return nil, err
	}
	trial := dialogue.Trial{Entry: args.Entry, From: args.From, Player: args.Player, Globals: globals, Parameters: params}
	g := d.Graph()
	run, n, inspection, err := g.Inspect(trial, args.Steps)
	if err != nil {
		return nil, fmt.Errorf("route after %d step(s): %w", n, err)
	}
	report, err := g.Explore([]dialogue.Trial{trial}, 1, args.Budget)
	if err != nil {
		return nil, err
	}
	result := &dialogueRouteResult{Node: run.Node(), Phase: run.Phase(), Text: run.Text(), Result: run.Result(), Steps: n, Inspection: inspection, Available: run.Routes(), Coverage: report}
	result.Command, result.Argument = run.Command()
	for i := range run.Count() {
		option, _ := run.Offer(i)
		result.Options = append(result.Options, option)
	}
	if args.Catalog != "" || args.Language != "" {
		if args.Catalog == "" {
			return nil, fmt.Errorf("supply a .aeloc catalog for localized routes")
		}
		catalog, err := s.interfaceSource(args.Catalog, ".aeloc")
		if err != nil {
			return nil, err
		}
		table, err := locales.Parse(catalog.data)
		if err != nil {
			return nil, err
		}
		var tr i18n.Game
		req := tr.Begin(i18n.NewGameCatalog(table), args.Language, nil, locales.Pseudo{})
		selection, err := req.Prepare(nil)
		if err != nil {
			return nil, err
		}
		if !tr.Publish(req, selection) {
			return nil, fmt.Errorf("language selection expired")
		}
		result.CatalogRevision = catalog.Revision
		result.Phrases = make(map[string]i18n.Result)
		if result.Text != "" {
			result.Phrases[result.Text] = tr.Translate(result.Text, nil)
		}
		for _, option := range result.Options {
			result.Phrases[option.Text] = tr.Translate(option.Text, nil)
			if option.Reason != "" {
				result.Phrases[option.Reason] = tr.Translate(option.Reason, nil)
			}
		}
	}
	return result, nil
}

type takeOutcome struct {
	Phase  sequence.Phase
	Branch string
	Facts  map[string]string
}
type takeDifference struct{ Key, Normal, Skipped string }
type unmetFact struct{ Key, Expected, Normal, Skipped string }
type takeComparison struct {
	Unmet           []unmetFact
	Normal, Skipped takeOutcome
	Equal           bool
	Differences     []takeDifference
}

func outcome(p *sequence.Rehearsal) takeOutcome {
	st := p.State()
	o := takeOutcome{Phase: st.Phase, Branch: st.Branch, Facts: map[string]string{}}
	for k, v := range p.Facts() {
		o.Facts[k] = aetext.FormatValue(v)
	}
	return o
}

func compareOutcomes(normal, skipped takeOutcome) *takeComparison {
	c := &takeComparison{Normal: normal, Skipped: skipped}
	diff := func(k, a, b string) {
		if a != b {
			c.Differences = append(c.Differences, takeDifference{k, a, b})
		}
	}
	diff("phase", string(normal.Phase), string(skipped.Phase))
	diff("branch", normal.Branch, skipped.Branch)
	keys := maps.Clone(normal.Facts)
	maps.Copy(keys, skipped.Facts)
	for _, k := range slices.Sorted(maps.Keys(keys)) {
		diff("facts."+k, normal.Facts[k], skipped.Facts[k])
	}
	c.Equal = len(c.Differences) == 0
	return c
}

func (s *Session) compareTakes(v interfaceSource, raw string) (*takeComparison, error) {
	var args struct {
		sequence.Route
		Globals map[string]string
		SkipAt  string
		Expect  map[string]string
	}
	args.SkipAt = "0"
	if err := readStoryRoute(raw, &args); err != nil {
		return nil, err
	}
	at, err := storyTick(args.SkipAt)
	if err != nil {
		return nil, fmt.Errorf("skipAt: %w", err)
	}
	fields, err := trialValues(args.Globals)
	if err != nil {
		return nil, err
	}
	db := map[string]aetext.Value{}
	for _, f := range fields {
		db[f.Name] = f.Value
	}
	d, err := sequence.Parse(v.data, v.Path)
	if err != nil {
		return nil, err
	}
	p, err := s.linkStory(v, d)
	if err != nil {
		return nil, err
	}
	ctx := context.Background()
	normal, err := p.Rehearse(db, args.Route)
	if err != nil {
		return nil, err
	}
	if _, err = normal.Seek(ctx, p.Duration()); err != nil {
		return nil, fmt.Errorf("play: %w", err)
	}
	skip, err := p.Rehearse(db, args.Route)
	if err != nil {
		return nil, err
	}
	if _, err = skip.Seek(ctx, at); err != nil {
		return nil, fmt.Errorf("skipAt: %w", err)
	}
	if err = skip.Skip(ctx); err != nil {
		return nil, fmt.Errorf("skip: %w", err)
	}
	c := compareOutcomes(outcome(normal), outcome(skip))
	expected, err := trialValues(args.Expect)
	if err != nil {
		return nil, err
	}
	for _, f := range expected {
		want := aetext.FormatValue(f.Value)
		if c.Normal.Facts[f.Name] != want || c.Skipped.Facts[f.Name] != want {
			c.Unmet = append(c.Unmet, unmetFact{f.Name, want, c.Normal.Facts[f.Name], c.Skipped.Facts[f.Name]})
		}
	}
	return c, nil
}
