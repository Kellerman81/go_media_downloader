package convert

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"
)

// Sources of a conversion, shown on the Conversions page.
const (
	SourceLibrary = "Library"
	SourceImport  = "Import"
	SourcePhotos  = "Photos"
)

// ErrCanceled ends a conversion an admin cancelled on the Conversions page;
// the callers skip that file and go on with the next.
var ErrCanceled = errors.New("conversion cancelled")

// Job is a conversion that runs or waits for its turn.
type Job struct {
	Added, Started time.Time // Started: zero while waiting
	Path           string
	Template       string
	Kind           string
	Source         string
	// Duration of the file and Position converted so far (0: not known).
	Duration, Position time.Duration
	ID                 uint64
}

// Running reports whether the job has its turn.
func (j *Job) Running() bool { return !j.Started.IsZero() }

type jobEntry struct {
	cancel context.CancelCauseFunc
	Job
}

type jobKey struct{}

// jobs are the conversions waiting and running. A mutex, not syncops: the
// page and Cancel need the state as it is now (waiting, running, gone),
// and it is a handful of entries.
var jobs struct {
	mu   sync.Mutex
	next uint64
	list []*jobEntry
}

// Turn waits for the turn to convert path with t (one conversion at a
// time: they use every core) and lists it on the Conversions page until
// done is called. The returned context ends when ctx ends or the
// conversion is cancelled; File reports its progress through it. A
// conversion cancelled while waiting returns ErrCanceled.
func Turn(
	ctx context.Context,
	path string,
	t *Template,
	source string,
) (context.Context, func(), error) {
	cctx, cancel := context.WithCancelCause(ctx)

	e := &jobEntry{cancel: cancel, Job: Job{Added: time.Now(), Path: path, Source: source}}
	if t != nil {
		e.Template, e.Kind = t.Name, t.Kind
	}

	jobs.mu.Lock()

	jobs.next++

	e.ID = jobs.next
	jobs.list = append(jobs.list, e)
	jobs.mu.Unlock()

	remove := func() {
		jobs.mu.Lock()

		jobs.list = slices.DeleteFunc(jobs.list, func(x *jobEntry) bool { return x == e })
		jobs.mu.Unlock()
		cancel(nil)
	}

	select {
	case sem <- struct{}{}:
		// Cancelled at the moment the turn came: give it back.
		if cctx.Err() != nil {
			<-sem

			err := Cause(cctx)

			remove()

			return nil, nil, err
		}

	case <-cctx.Done():
		err := Cause(cctx)

		remove()

		return nil, nil, err
	}

	jobs.mu.Lock()

	e.Started = time.Now()
	jobs.mu.Unlock()

	return context.WithValue(cctx, jobKey{}, e), func() {
		<-sem
		remove()
	}, nil
}

// Cause is the error a conversion context ended with: ErrCanceled when an
// admin cancelled it, else the context's own error.
func Cause(ctx context.Context) error {
	if errors.Is(context.Cause(ctx), ErrCanceled) {
		return ErrCanceled
	}

	return ctx.Err()
}

// Jobs are the conversions now: the running one first, then the waiting
// ones in the order they came.
func Jobs() []Job {
	jobs.mu.Lock()

	out := make([]Job, 0, len(jobs.list))
	for i := range jobs.list {
		out = append(out, jobs.list[i].Job)
	}

	jobs.mu.Unlock()

	slices.SortStableFunc(out, func(a, b Job) int {
		switch {
		case a.Running() && !b.Running():
			return -1
		case b.Running() && !a.Running():
			return 1
		}

		return a.Added.Compare(b.Added)
	})

	return out
}

// Cancel ends a waiting or running conversion; false when it is gone.
func Cancel(id uint64) bool {
	jobs.mu.Lock()
	defer jobs.mu.Unlock()

	for i := range jobs.list {
		if jobs.list[i].ID != id {
			continue
		}

		jobs.list[i].cancel(ErrCanceled)

		// A waiting one leaves the list now, not when its caller wakes
		// up; a running one stays until ffmpeg has stopped.
		if !jobs.list[i].Running() {
			jobs.list = slices.Delete(jobs.list, i, i+1)
		}

		return true
	}

	return false
}

// setProgress records how far the conversion of ctx is (File).
func setProgress(ctx context.Context, duration, position time.Duration) {
	e, _ := ctx.Value(jobKey{}).(*jobEntry)
	if e == nil {
		return
	}

	jobs.mu.Lock()

	if duration > 0 {
		e.Duration = duration
	}

	e.Position = position
	jobs.mu.Unlock()
}
