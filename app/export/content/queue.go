package content

import (
	"context"
	"errors"
	"slices"
	"sync"
)

type Phase string

const (
	Queued      Phase = "queued"
	Discovering Phase = "discovering"
	Downloading Phase = "downloading"
	Verifying   Phase = "verifying"
	Ready       Phase = "ready"
	Failed      Phase = "failed"
	Cancelled   Phase = "cancelled"
)

type Progress struct {
	Phase     Phase `json:"phase"`
	Verified  int64 `json:"verifiedBytes"`
	Total     int64 `json:"totalBytes"`
	Consumers int   `json:"consumers"`
}

type Priority uint8

const (
	Prefetch Priority = iota
	Foreground
)

// Queue serializes writes to one store. The session owns it and calls Close on shutdown.
type Queue struct {
	mu      sync.Mutex
	store   string
	closed  bool
	active  *transfer
	pending []*transfer
}

type source struct {
	location, revision string
	quota              int64
}

type transfer struct {
	source
	priority Priority
	ctx      context.Context
	cancel   context.CancelFunc
	done     chan struct{}
	progress Progress
	result   Result
	err      error
}

// Request represents one consumer. Cancelling it never aborts another consumer's download.
type Request struct {
	queue     *Queue
	task      *transfer
	cancelled chan struct{}
}

func NewQueue(store string) *Queue { return &Queue{store: store} }

func (q *Queue) Request(location, revision string, quota int64, priority Priority) (*Request, error) {
	if q.store == "" || !validDigest(revision) || quota <= 0 || priority > Foreground || len(location) > 8192 {
		return nil, errors.New("invalid content request")
	}
	if _, err := newRemote(location); err != nil {
		return nil, err
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return nil, errors.New("content queue closed")
	}
	key := source{location, revision, quota}
	job := q.active
	if job == nil || job.source != key || job.progress.Consumers == 0 {
		job = nil
		for _, t := range q.pending {
			if t.source == key {
				job = t
				break
			}
		}
	}
	if job == nil {
		if len(q.pending) >= 8 {
			return nil, errors.New("content queue full")
		}
		ctx, cancel := context.WithCancel(context.Background())
		job = &transfer{source: key, ctx: ctx, cancel: cancel, done: make(chan struct{}), progress: Progress{Phase: Queued}}
		q.pending = append(q.pending, job)
	}
	if job.progress.Consumers >= 32 {
		return nil, errors.New("too many consumers of one download")
	}
	job.progress.Consumers++
	job.priority = max(job.priority, priority)
	q.start()
	return &Request{queue: q, task: job, cancelled: make(chan struct{})}, nil
}

func (q *Queue) start() {
	if q.closed || q.active != nil || len(q.pending) == 0 {
		return
	}
	i := 0
	for k, job := range q.pending {
		if job.priority > q.pending[i].priority {
			i = k
		}
	}
	job := q.pending[i]
	q.pending = slices.Delete(q.pending, i, i+1)
	q.active = job
	job.progress.Phase = Discovering
	go q.run(job)
}

func (q *Queue) run(job *transfer) {
	observe := func(phase Phase, verified, total int64) {
		q.mu.Lock()
		job.progress.Phase = phase
		job.progress.Verified = verified
		job.progress.Total = total
		q.mu.Unlock()
	}
	out, err := fetch(job.ctx, job.location, q.store, job.revision, job.quota, observe)
	q.mu.Lock()
	defer q.mu.Unlock()
	job.result = out
	job.finish(err)
	q.active = nil
	q.start()
}

func (job *transfer) finish(err error) {
	job.cancel()
	job.err = err
	switch {
	case errors.Is(err, context.Canceled):
		job.progress.Phase = Cancelled
	case err != nil:
		job.progress.Phase = Failed
	default:
		job.progress.Phase = Ready
	}
	close(job.done)
}

func (r *Request) Progress() Progress {
	r.queue.mu.Lock()
	defer r.queue.mu.Unlock()
	p := r.task.progress
	select {
	case <-r.cancelled:
		p.Phase = Cancelled
	default:
	}
	return p
}

func (r *Request) Cancel() {
	q, job := r.queue, r.task
	q.mu.Lock()
	defer q.mu.Unlock()
	select {
	case <-r.cancelled:
		return
	case <-job.done:
		return
	default:
	}
	close(r.cancelled)
	job.progress.Consumers--
	if job.progress.Consumers > 0 {
		return
	}
	if job == q.active {
		job.cancel()
		return
	}
	i := slices.Index(q.pending, job)
	q.pending = slices.Delete(q.pending, i, i+1)
	job.finish(context.Canceled)
}

// Done closes when the shared transfer finishes, including cleanup after its last cancellation.
func (r *Request) Done() <-chan struct{} { return r.task.done }

// Wait is for background callers. UI code polls Progress until it observes a terminal phase.
func (r *Request) Wait(ctx context.Context) (Result, error) {
	select {
	case <-r.task.done:
	case <-r.cancelled:
		return Result{}, context.Canceled
	case <-ctx.Done():
		r.Cancel()
		select {
		case <-r.cancelled:
			return Result{}, ctx.Err()
		default:
		}
	}
	select {
	case <-r.cancelled:
		return Result{}, context.Canceled
	default:
	}
	out := r.task.result
	out.Plan.Added = slices.Clone(out.Plan.Added)
	out.Plan.Changed = slices.Clone(out.Plan.Changed)
	out.Plan.Removed = slices.Clone(out.Plan.Removed)
	return out, r.task.err
}

func (q *Queue) Close() {
	q.mu.Lock()
	q.closed = true
	for _, job := range q.pending {
		job.finish(context.Canceled)
	}
	q.pending = nil
	job := q.active
	if job != nil {
		job.cancel()
	}
	q.mu.Unlock()
	if job != nil {
		<-job.done
	}
}
