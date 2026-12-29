package content

import "context"

// Checkpoint identifies a storage boundary. A pending selection is durable only after Committed.
type Checkpoint struct {
	Step     Step
	Revision string
	Verified int64
	Total    int64
}

type Step string

const (
	BlockVerified Step = "block-verified"
	CheckingFiles Step = "checking-files"
	Committing    Step = "committing"
	Committed     Step = "committed"
)

type traceKey struct{}

// WithTrace observes an update synchronously on its worker. Callbacks must not call back into the store.
func WithTrace(ctx context.Context, report func(Checkpoint)) context.Context {
	return context.WithValue(ctx, traceKey{}, report)
}

func trace(ctx context.Context, event Checkpoint) {
	if report, _ := ctx.Value(traceKey{}).(func(Checkpoint)); report != nil {
		report(event)
	}
}
