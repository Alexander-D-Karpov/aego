// Package democheck validates component Try contracts against the existing docs registry and observations from its real native/web Try runtime.
package democheck

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strings"
	"sync"
)

type AuthorTool struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type Text struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Input       string `json:"input"`
}
type Environment struct {
	// Mode is runtime or authoring. Authoring never counts as execution of a native-only runtime feature; the page must display Reason in RU and EN.
	Mode   string            `json:"mode"`
	Reason map[string]string `json:"reason,omitempty"`
}
type Expectation struct {
	Observable string `json:"observable"`
	// Equals can be any JSON scalar/array/object; nil is a legitimate value.
	Equals json.RawMessage `json:"equals"`
	// Changes prevents a no-op action or a permanently painted preview from satisfying the acceptance test merely by starting in its expected state.
	Changes bool `json:"changes"`
	// Tolerance is an explicit absolute bound for numeric simulation values. Nonnumeric values are always compared exactly.
	Tolerance float64 `json:"tolerance,omitempty"`
}
type InputStep struct {
	Keys   []string `json:"keys,omitempty"`
	Frames int      `json:"frames"`
}

// FieldEdit configures an editable prerequisite before measuring a property.
type FieldEdit struct {
	Field string          `json:"field"`
	Value json.RawMessage `json:"value"`
}

type Action struct {
	Title           map[string]string `json:"title,omitempty"`
	Author          string            `json:"author,omitempty"`
	ExpectedWarning string            `json:"expectedWarning,omitempty"`
	Setup           []FieldEdit       `json:"setup,omitempty"`
	ID              string            `json:"id"`
	Field           string            `json:"field,omitempty"`
	Value           json.RawMessage   `json:"value,omitempty"`
	// ScriptToggle is the Inspector's attachment Enabled switch on the selected component's node, not a synthetic field on the demonstrated component.
	ScriptToggle *ScriptToggle `json:"scriptToggle,omitempty"`
	Expected     []Expectation `json:"expected"`
	// Gameplay input advances the actual Try world in bounded fixed steps.
	Keys   []string    `json:"keys,omitempty"`
	Frames int         `json:"frames,omitempty"`
	Inputs []InputStep `json:"inputs,omitempty"`
	// Visual is opt-in for actions whose result must be visible in Game View.
	Visual *VisualExpectation `json:"visual,omitempty"`
}
type ScriptToggle struct {
	Script  string `json:"script"`
	Enabled *bool  `json:"enabled"`
}
type VisualExpectation struct {
	MinChangedPixels         int `json:"minChangedPixels"`
	MaxResetDifferencePixels int `json:"maxResetDifferencePixels"`
}
type Contract struct {
	Version     int    `json:"version"`
	ComponentID string `json:"componentID"`
	DemoID      string `json:"demoID"`
	DocumentID  string `json:"documentID"`
	// Scene is the existing registry entry's Try source identifier, not a second scene implementation.
	Scene          string                 `json:"scene"`
	Identity       string                 `json:"identity"`
	Dependencies   []string               `json:"dependencies"`
	EditableFields []string               `json:"editableFields"`
	CoveredFields  []string               `json:"coveredFields,omitempty"`
	AuthorTools    []AuthorTool           `json:"authorTools,omitempty"`
	Actions        []Action               `json:"actions"`
	Reset          string                 `json:"reset"`
	Languages      map[string]Text        `json:"languages"`
	Environments   map[string]Environment `json:"environments"`
	WarmupFrames   int                    `json:"warmupFrames,omitempty"`
}

// Component is derived from real Component Registry entries, never from all documentation items.
type Component struct {
	ID, DocumentID, Scene, Identity string
	Fields                          []string
	RuntimeFields                   []string
	Methods, Signals                []string
	Members                         map[string][]string `json:",omitempty"`
}
type Observation struct {
	Identity     string
	Components   []string
	Dependencies []string
	// Observables are deterministic, contract-selected values. Volatile clocks, random IDs and whole-frame noise must not be used as reset assertions.
	Observables      map[string]json.RawMessage
	RuntimeExecuting bool
	// Frames are RGBA Game View captures. Web probes include one per language.
	Frames []Frame `json:"frames,omitempty"`
}
type Frame struct {
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Pixels []byte `json:"pixels"`
}

// Runner drives the same prepared scene through Open, Action and Reset. Missing runners report NOT RUN.
type Runner interface {
	Open(context.Context, Contract, string) (Instance, error)
}

// BrowserPool opts into concurrent web probes. Each worker owns one independent browser session.
type BrowserPool interface {
	BrowserWorkers(environment string) []Runner
}

type Instance interface {
	Observe(context.Context) (Observation, error)
	Action(context.Context, Action) error
	Reset(context.Context, string) error
	Close() error
}
type Result struct {
	// NestedActions records declared typed edits. VerifiedEnvironments records execution separately.
	NestedActions map[string][]string `json:"nestedActions,omitempty"`
	ComponentID   string              `json:"componentID"`
	DemoID        string              `json:"demoID,omitempty"`
	Errors        []string            `json:"errors,omitempty"`
	Environments  []string            `json:"verifiedEnvironments,omitempty"`
}
type Report struct {
	PublicComponents   int      `json:"publicComponents"`
	VerifiedComponents int      `json:"verifiedComponents"`
	Results            []Result `json:"results"`
	Errors             []string `json:"errors,omitempty"`
}

func (r Report) Passed() bool {
	return r.PublicComponents > 0 && r.VerifiedComponents == r.PublicComponents && len(r.Errors) == 0
}
func (r Report) Error() error {
	if r.Passed() {
		return nil
	}
	return fmt.Errorf("component Try coverage: %d/%d verified, %d registry errors", r.VerifiedComponents, r.PublicComponents, len(r.Errors))
}
func unique(values []string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, v := range values {
		if strings.TrimSpace(v) == "" || out[v] {
			return nil, fmt.Errorf("empty or duplicate ID %q", v)
		}
		out[v] = true
	}
	return out, nil
}
func Check(ctx context.Context, components []Component, contracts []Contract, runner Runner) Report {
	r := Report{PublicComponents: len(components)}
	counts, ids, demoIDs := map[string]int{}, map[string]bool{}, map[string]int{}
	for _, c := range contracts {
		counts[c.ComponentID]++
		demoIDs[c.DemoID]++
	}
	for _, c := range components {
		if c.ID == "" || ids[c.ID] {
			r.Errors = append(r.Errors, "empty or duplicate component ID: "+c.ID)
		}
		ids[c.ID] = true
	}
	for _, c := range contracts {
		if !ids[c.ComponentID] {
			r.Errors = append(r.Errors, "contract for unknown component: "+c.ComponentID)
		}
	}
	if len(components) == 0 {
		r.Errors = append(r.Errors, "empty Component Registry cannot satisfy coverage")
	}
	ordered := append([]Component(nil), components...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].ID < ordered[j].ID })
	var probes []probe
	for _, component := range ordered {
		result := Result{ComponentID: component.ID}
		if counts[component.ID] != 1 {
			result.Errors = append(result.Errors, fmt.Sprintf("expected one contract, found %d", counts[component.ID]))
			r.Results = append(r.Results, result)
			continue
		}
		var c Contract
		for _, v := range contracts {
			if v.ComponentID == component.ID {
				c = v
				break
			}
		}
		result.DemoID = c.DemoID
		result.NestedActions = nestedActionIDs(component, c)
		if err := validate(component, c); err != nil {
			result.Errors = append(result.Errors, err.Error())
		}
		if demoIDs[c.DemoID] != 1 {
			result.Errors = append(result.Errors, "DemoID is not unique")
		}
		if len(result.Errors) == 0 {
			if runner == nil {
				result.Errors = append(result.Errors, "runtime probe is absent: NOT RUN")
			} else {
				envs := make([]string, 0, len(c.Environments))
				for name := range c.Environments {
					envs = append(envs, name)
				}
				sort.Strings(envs)
				for _, env := range envs {
					probes = append(probes, probe{index: len(r.Results), contract: c, env: env})
				}
			}
		}
		r.Results = append(r.Results, result)
	}
	runProbes(ctx, probes, runner)
	for _, job := range probes {
		result := &r.Results[job.index]
		if job.err != nil {
			result.Errors = append(result.Errors, job.env+": "+job.err.Error())
		} else {
			result.Environments = append(result.Environments, job.env)
		}
	}
	for _, result := range r.Results {
		if len(result.Errors) == 0 {
			r.VerifiedComponents++
		}
	}
	return r
}

type probe struct {
	index    int
	contract Contract
	env      string
	err      error
}

func runProbes(ctx context.Context, jobs []probe, runner Runner) {
	pool, parallel := runner.(BrowserPool)
	var wg sync.WaitGroup
	queued := make(map[string]bool)
	if parallel {
		for _, env := range []string{"chromium", "firefox"} {
			workers := pool.BrowserWorkers(env)
			if len(workers) == 0 {
				continue
			}
			var batch []*probe
			for i := range jobs {
				if jobs[i].env == env {
					batch = append(batch, &jobs[i])
				}
			}
			// Front-load long experiments so the last worker won't inherit the whole tail.
			sort.SliceStable(batch, func(i, j int) bool { return len(batch[i].contract.Actions) > len(batch[j].contract.Actions) })
			queue := make(chan *probe, len(batch))
			for _, job := range batch {
				queue <- job
			}
			close(queue)
			queued[env] = true
			for _, worker := range workers {
				wg.Go(func() {
					for job := range queue {
						job.err = ProbeActions(ctx, job.contract, job.env, worker)
					}
				})
			}
		}
	}
	// Native SDL and GL contexts stay on the caller's locked OS thread.
	for i := range jobs {
		job := &jobs[i]
		if !queued[job.env] {
			job.err = ProbeActions(ctx, job.contract, job.env, runner)
		}
	}
	wg.Wait()
}

// Require a receipt from the selected runtime component alongside a separate functional observation of the same action.
func validateComponentAPI(component Component, actions []Action) error {
	required := map[string]bool{}
	for _, method := range component.Methods {
		required[component.ID+".Method.Count:"+strings.TrimPrefix(method, component.ID+".")] = false
	}
	for _, signal := range component.Signals {
		required[component.ID+".Signal.Count:"+strings.TrimPrefix(signal, component.ID+".")] = false
	}
	for _, action := range actions {
		var receipts []string
		functional := false
		for _, e := range action.Expected {
			if !strings.Contains(e.Observable, ".Method.Count:") && !strings.Contains(e.Observable, ".Signal.Count:") {
				functional = functional || e.Changes
				continue
			}
			if _, exists := required[e.Observable]; !exists {
				return fmt.Errorf("unregistered component method or signal in %s: %s", action.ID, e.Observable)
			}
			var count uint64
			if e.Changes && json.Unmarshal(e.Equals, &count) == nil && count > 0 && e.Tolerance == 0 {
				receipts = append(receipts, e.Observable)
			}
		}
		if functional || action.Visual != nil {
			for _, name := range receipts {
				required[name] = true
			}
		}
	}
	var missing []string
	for name, covered := range required {
		if !covered {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return fmt.Errorf("public API requires a tested call or signal and its effect: %s", strings.Join(missing, ", "))
	}
	return nil
}

func validate(component Component, c Contract) error {
	if c.Version != 1 || c.DemoID == "" || c.DocumentID != component.DocumentID || c.Scene == "" || c.Scene != component.Scene || c.Identity == "" || c.Identity != component.Identity {
		return errors.New("invalid contract identity or source binding")
	}
	fields, err := unique(component.Fields)
	if err != nil {
		return fmt.Errorf("component schema: %w", err)
	}
	edits, err := unique(c.EditableFields)
	if err != nil {
		return err
	}
	covered, err := unique(c.CoveredFields)
	if err != nil {
		return err
	}
	runtimeFields, err := unique(component.RuntimeFields)
	if err != nil {
		return err
	}
	for _, f := range component.RuntimeFields {
		if !fields[f] {
			return fmt.Errorf("runtime field is absent in schema: %s", f)
		}
		if edits[f] {
			return fmt.Errorf("runtime field requires an observable change instead of an authoring edit: %s", f)
		}
	}
	for _, f := range c.CoveredFields {
		if !fields[f] {
			return fmt.Errorf("observed field is absent in schema: %s", f)
		}
		if !runtimeFields[f] && !edits[f] {
			return fmt.Errorf("authoring field requires an edit action: %s", f)
		}
		found := false
		for _, action := range c.Actions {
			for _, expect := range action.Expected {
				if expect.Observable == f && expect.Changes {
					found = true
				}
			}
		}
		if !found {
			return fmt.Errorf("field has no observable change: %s", f)
		}
	}
	var missing []error
	for _, f := range component.Fields {
		if runtimeFields[f] && !covered[f] {
			missing = append(missing, fmt.Errorf("public runtime field %s is missing a changed observation in CoveredFields", f))
		} else if !edits[f] && !covered[f] {
			missing = append(missing, fmt.Errorf("public schema field %s is missing from contract EditableFields", f))
		}
	}
	if len(missing) > 0 {
		return errors.Join(missing...)
	}
	for field := range edits {
		if !fields[field] {
			return fmt.Errorf("editable field is absent in schema: %s", field)
		}
	}
	if _, err = unique(c.Dependencies); err != nil {
		return err
	}
	for _, lang := range []string{"en", "ru"} {
		t, ok := c.Languages[lang]
		if !ok || strings.TrimSpace(t.Title) == "" || strings.TrimSpace(t.Description) == "" || strings.TrimSpace(t.Input) == "" {
			return fmt.Errorf("missing %s name, description or input hint", lang)
		}
	}
	if c.Reset == "" || len(c.Actions) == 0 || len(c.Actions) > 256 {
		return errors.New("reset and 1..256 actions are required")
	}
	if c.WarmupFrames < 0 || c.WarmupFrames > 600 {
		return errors.New("warmup exceeds the 600 frame budget")
	}
	actionIDs := map[string]bool{}
	modified := map[string]bool{}
	seenTools := make(map[string]bool, len(c.AuthorTools))
	for _, tool := range c.AuthorTools {
		if tool.ID == "" || len(tool.ID) > 64 || seenTools[tool.ID] || strings.TrimSpace(tool.Label) == "" {
			return fmt.Errorf("invalid or duplicate authoring tool %q", tool.ID)
		}
		seenTools[tool.ID] = true
	}
	for _, a := range c.Actions {
		if a.ID == "" || actionIDs[a.ID] {
			return errors.New("empty or duplicate action ID")
		}
		actionIDs[a.ID] = true
		if len(a.ExpectedWarning) > 512 || strings.TrimSpace(a.ExpectedWarning) != a.ExpectedWarning {
			return fmt.Errorf("invalid expected warning in %s", a.ID)
		}
		if len(a.Setup) > 8 {
			return fmt.Errorf("too many prerequisite edits: %s", a.ID)
		}
		seenSetup := map[string]bool{}
		for _, edit := range a.Setup {
			if !edits[edit.Field] || edit.Field == a.Field || seenSetup[edit.Field] || !json.Valid(edit.Value) {
				return fmt.Errorf("invalid prerequisite edit in %s: %s", a.ID, edit.Field)
			}
			seenSetup[edit.Field] = true
		}
		if a.Frames < 0 || a.Frames > 600 || len(a.Keys) > 8 || len(a.Inputs) > 8 {
			return fmt.Errorf("action exceeds its frame or key budget: %s", a.ID)
		}
		if _, err := unique(a.Keys); err != nil {
			return fmt.Errorf("action input: %w", err)
		}
		inputFrames := a.Frames
		if inputFrames == 0 && len(a.Keys) != 0 {
			inputFrames = c.WarmupFrames
			if inputFrames == 0 {
				inputFrames = 4
			}
		}
		for _, step := range a.Inputs {
			inputFrames += step.Frames
			if step.Frames < 1 || step.Frames > 600 || inputFrames > 600 || len(step.Keys) > 8 {
				return fmt.Errorf("input sequence exceeds its frame or key budget: %s", a.ID)
			}
			if _, err := unique(step.Keys); err != nil {
				return fmt.Errorf("input sequence: %w", err)
			}
		}
		if a.Author != "" {
			if a.Field != "" || a.ScriptToggle != nil || len(a.Value) != 0 || !seenTools[a.Author] {
				return fmt.Errorf("invalid authoring command: %s", a.ID)
			}
			for _, e := range a.Expected {
				field := strings.TrimSuffix(e.Observable, ".SHA256")
				if e.Changes && edits[field] {
					modified[field] = true
				}
			}
		} else if a.ScriptToggle != nil {
			if a.Field != "" || len(a.Value) != 0 || a.ScriptToggle.Enabled == nil || strings.TrimSpace(a.ScriptToggle.Script) != a.ScriptToggle.Script || a.ScriptToggle.Script == "" || len(a.ScriptToggle.Script) > 256 {
				return fmt.Errorf("invalid script attachment action: %s", a.ID)
			}
		} else if a.Field != "" {
			if !edits[a.Field] {
				return fmt.Errorf("action field is not editable: %s", a.Field)
			}
			if !json.Valid(a.Value) {
				return fmt.Errorf("invalid action value: %s", a.ID)
			}
			modified[a.Field] = true
		} else if len(a.Value) != 0 || (len(a.Keys) == 0 && len(a.Inputs) == 0) {
			return fmt.Errorf("action has no supported operation: %s", a.ID)
		}
		if len(a.Expected) == 0 {
			return fmt.Errorf("action has no observable result: %s", a.ID)
		}
		if a.Visual != nil && (a.Visual.MinChangedPixels <= 0 || a.Visual.MaxResetDifferencePixels < 0) {
			return fmt.Errorf("invalid visual expectation: %s", a.ID)
		}
		changed := false
		seen := map[string]bool{}
		for _, e := range a.Expected {
			if e.Observable == "" || seen[e.Observable] || !json.Valid(e.Equals) || e.Tolerance < 0 || math.IsNaN(e.Tolerance) || math.IsInf(e.Tolerance, 0) {
				return fmt.Errorf("invalid/duplicate expectation in %s", a.ID)
			}
			seen[e.Observable] = true
			changed = changed || e.Changes
		}
		if !changed {
			return fmt.Errorf("action must demonstrate a state change: %s", a.ID)
		}
	}
	if err := checkNestedActions(component, c); err != nil {
		return err
	}
	for f := range edits {
		if !modified[f] {
			return fmt.Errorf("editable field has no tested action: %s", f)
		}
	}
	if len(c.Environments) == 0 {
		return errors.New("compatibility environments are absent")
	}
	// Both platforms must be accounted for. A truthful authoring scenario is allowed for native-only features, not silently omitting their web entry.
	hasNative, hasWeb := false, false
	for env, compat := range c.Environments {
		if env == "native" {
			hasNative = true
		} else if env == "chromium" || env == "firefox" || env == "webkit" {
			hasWeb = true
		} else {
			return fmt.Errorf("unknown environment: %s", env)
		}
		if compat.Mode != "runtime" && compat.Mode != "authoring" {
			return fmt.Errorf("unknown compatibility mode: %s", env)
		}
		if compat.Mode == "authoring" && (strings.TrimSpace(compat.Reason["en"]) == "" || strings.TrimSpace(compat.Reason["ru"]) == "") {
			return fmt.Errorf("authoring-only limitation is not localized: %s", env)
		}
	}
	if !hasNative || !hasWeb {
		return errors.New("native and at least one web environment are required")
	}
	return validateComponentAPI(component, c.Actions)
}

// MatchesObservable compares canonical readbacks and applies an explicit tolerance to scalar values or each numeric coordinate of a vector.
func MatchesObservable(a, b json.RawMessage, tolerance float64) bool {
	if !json.Valid(a) || !json.Valid(b) {
		return false
	}
	if tolerance == 0 {
		return equalJSON(a, b)
	}
	var x, y any
	da, db := json.NewDecoder(bytes.NewReader(a)), json.NewDecoder(bytes.NewReader(b))
	da.UseNumber()
	db.UseNumber()
	if da.Decode(&x) != nil || db.Decode(&y) != nil {
		return false
	}
	return comparableValue(x, y, tolerance)
}

func comparableValue(x, y any, tolerance float64) bool {
	if xs, ok := x.([]any); ok {
		ys, ok := y.([]any)
		if !ok || len(xs) != len(ys) {
			return false
		}
		for i := range xs {
			if !comparableValue(xs[i], ys[i], tolerance) {
				return false
			}
		}
		return true
	}
	xn, xok := x.(json.Number)
	yn, yok := y.(json.Number)
	if !xok || !yok {
		return reflect.DeepEqual(x, y)
	}
	xf, xe := xn.Float64()
	yf, ye := yn.Float64()
	return xe == nil && ye == nil && math.Abs(xf-yf) <= tolerance
}

func checkObservation(c Contract, env string, o Observation) error {
	if o.Identity != c.Identity {
		return errors.New("probe loaded a different or stale Try payload")
	}
	components, err := unique(o.Components)
	if err != nil {
		return err
	}
	if !components[c.ComponentID] {
		return errors.New("loaded scene does not contain the demonstrated component")
	}
	deps, err := unique(o.Dependencies)
	if err != nil {
		return err
	}
	for _, id := range c.Dependencies {
		if !deps[id] {
			return fmt.Errorf("unresolved dependency: %s", id)
		}
	}
	if c.Environments[env].Mode == "authoring" && o.RuntimeExecuting {
		return errors.New("authoring-only demo falsely claims runtime execution")
	}
	if c.Environments[env].Mode == "runtime" && !o.RuntimeExecuting {
		return errors.New("runtime demo did not execute")
	}
	return nil
}
func equalJSON(a, b json.RawMessage) bool {
	var x, y any
	da, db := json.NewDecoder(bytes.NewReader(a)), json.NewDecoder(bytes.NewReader(b))
	da.UseNumber()
	db.UseNumber()
	if da.Decode(&x) != nil || db.Decode(&y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

func frameDifference(a, b Frame) (int, error) {
	if a.Width <= 0 || a.Height <= 0 || a.Width > 4096 || a.Height > 4096 || a.Width*a.Height > 4*1024*1024 || a.Width != b.Width || a.Height != b.Height || len(a.Pixels) != a.Width*a.Height*4 || len(b.Pixels) != len(a.Pixels) {
		return 0, errors.New("missing, invalid or differently sized Game View frame")
	}
	changed := 0
	for i := 0; i < len(a.Pixels); i += 4 {
		if a.Pixels[i] != b.Pixels[i] || a.Pixels[i+1] != b.Pixels[i+1] || a.Pixels[i+2] != b.Pixels[i+2] || a.Pixels[i+3] != b.Pixels[i+3] {
			changed++
		}
	}
	return changed, nil
}

// ProbeActions executes the declared experiments in one environment.
func ProbeActions(ctx context.Context, c Contract, env string, r Runner) (err error) {
	if r == nil || len(c.Actions) == 0 {
		return errors.New("actions and a runtime runner are required")
	}
	if _, ok := c.Environments[env]; !ok {
		return fmt.Errorf("environment %q is absent from the contract", env)
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	instance, err := r.Open(ctx, c, env)
	if err != nil {
		return err
	}
	if instance == nil {
		return errors.New("probe returned no instance")
	}
	defer func() { err = errors.Join(err, instance.Close()) }()
	// Controlled worlds stay at their current tick between requests.
	if err = instance.Reset(ctx, c.Reset); err != nil {
		return fmt.Errorf("initial reset: %w", err)
	}
	for _, action := range c.Actions {
		observe := instance.Observe
		if scoped, ok := instance.(interface {
			ObserveAction(context.Context, Action) (Observation, error)
		}); ok {
			observe = func(ctx context.Context) (Observation, error) { return scoped.ObserveAction(ctx, action) }
		}
		before, e := observe(ctx)
		if e != nil {
			return e
		}
		if e = checkObservation(c, env, before); e != nil {
			return e
		}
		original := before
		for _, edit := range action.Setup {
			if err = instance.Action(ctx, Action{ID: action.ID, Field: edit.Field, Value: edit.Value}); err != nil {
				return fmt.Errorf("setup %s for %s: %w", edit.Field, action.ID, err)
			}
		}
		if len(action.Setup) > 0 {
			before, e = observe(ctx)
			if e != nil {
				return e
			}
			if e = checkObservation(c, env, before); e != nil {
				return e
			}
		}
		if err = instance.Action(ctx, action); err != nil {
			return fmt.Errorf("action %s: %w", action.ID, err)
		}
		after, e := observe(ctx)
		if e != nil {
			return e
		}
		if e = checkObservation(c, env, after); e != nil {
			return e
		}
		if action.Visual != nil {
			wantFrames := 1
			if env != "native" {
				wantFrames = 2 // EN and RU must each have an actual browser frame.
			}
			if len(before.Frames) != wantFrames || len(after.Frames) != wantFrames {
				return fmt.Errorf("action %s: missing Game View frames", action.ID)
			}
			for i := range before.Frames {
				diff, e := frameDifference(before.Frames[i], after.Frames[i])
				if e != nil {
					return fmt.Errorf("action %s: %w", action.ID, e)
				}
				if diff < action.Visual.MinChangedPixels {
					return fmt.Errorf("action %s: Game View changed %d pixels, need %d", action.ID, diff, action.Visual.MinChangedPixels)
				}
			}
		}
		for _, expect := range action.Expected {
			a, ok := after.Observables[expect.Observable]
			if !ok || !MatchesObservable(a, expect.Equals, expect.Tolerance) {
				return fmt.Errorf("action %s: unexpected observable %s: got %s, want %s (tolerance %g)", action.ID, expect.Observable, a, expect.Equals, expect.Tolerance)
			}
			b, ok := before.Observables[expect.Observable]
			if !ok || !json.Valid(b) {
				return fmt.Errorf("action %s: baseline observable missing: %s", action.ID, expect.Observable)
			}
			if expect.Changes && MatchesObservable(a, b, expect.Tolerance) {
				return fmt.Errorf("action %s: observable did not change: %s", action.ID, expect.Observable)
			}
		}
		if err = instance.Reset(ctx, c.Reset); err != nil {
			return fmt.Errorf("reset after action: %w", err)
		}
		reset, e := observe(ctx)
		if e != nil {
			return e
		}
		if e = checkObservation(c, env, reset); e != nil {
			return e
		}
		if action.Visual != nil {
			if len(reset.Frames) != len(original.Frames) {
				return fmt.Errorf("reset after %s: missing Game View frames", action.ID)
			}
			for i := range before.Frames {
				diff, e := frameDifference(original.Frames[i], reset.Frames[i])
				if e != nil {
					return fmt.Errorf("reset after %s: %w", action.ID, e)
				}
				if diff > action.Visual.MaxResetDifferencePixels {
					return fmt.Errorf("reset after %s: Game View differs in %d pixels, maximum %d", action.ID, diff, action.Visual.MaxResetDifferencePixels)
				}
			}
		}
		for _, expect := range action.Expected {
			if !MatchesObservable(original.Observables[expect.Observable], reset.Observables[expect.Observable], expect.Tolerance) {
				return fmt.Errorf("reset did not restore observable: %s", expect.Observable)
			}
		}
	}
	return nil
}
