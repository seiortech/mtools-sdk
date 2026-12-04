package job

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type dummyJob struct {
	runFn func(ctx context.Context, progress func(Progress)) (Result, error)
}

func (d dummyJob) Run(ctx context.Context, progress func(Progress)) (Result, error) {
	return d.runFn(ctx, progress)
}

func TestQueueExecution(t *testing.T) {
	var mu sync.Mutex
	notified := 0
	q := NewQueue(2, func() {
		mu.Lock()
		notified++
		mu.Unlock()
	})

	id := q.Enqueue("test", dummyJob{
		runFn: func(ctx context.Context, progress func(Progress)) (Result, error) {
			progress(Progress{Done: 50, Total: 100, Unit: "%", Message: "halfway"})
			return Result{Outputs: []string{"/path/out"}, Summary: "done"}, nil
		},
	})

	// Wait for completion
	var rec JobRecord
	for i := 0; i < 50; i++ {
		time.Sleep(10 * time.Millisecond)
		r, ok := q.GetRecord(id)
		if ok && (r.Status == StatusSucceeded || r.Status == StatusFailed) {
			rec = r
			break
		}
	}

	if rec.Status != StatusSucceeded {
		t.Fatalf("expected job Succeeded, got status %v (err: %s)", rec.Status, rec.Error)
	}
	if len(rec.Result.Outputs) != 1 || rec.Result.Outputs[0] != "/path/out" {
		t.Errorf("unexpected outputs: %+v", rec.Result.Outputs)
	}
	if rec.Progress.Done != 50 {
		t.Errorf("expected Progress.Done == 50, got %v", rec.Progress.Done)
	}
}

func TestQueueSubscribe(t *testing.T) {
	q := NewQueue(1, nil)
	var mu sync.Mutex
	notified := 0
	unsub := q.Subscribe(func() {
		mu.Lock()
		notified++
		mu.Unlock()
	})
	defer unsub()

	q.Enqueue("test", dummyJob{
		runFn: func(ctx context.Context, progress func(Progress)) (Result, error) {
			progress(Progress{Done: 100, Total: 100})
			return Result{Summary: "done"}, nil
		},
	})

	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	count := notified
	mu.Unlock()
	if count == 0 {
		t.Errorf("expected subscriber to be notified, got 0")
	}

	unsub()
	before := count
	q.Enqueue("test2", dummyJob{
		runFn: func(ctx context.Context, progress func(Progress)) (Result, error) {
			return Result{Summary: "done"}, nil
		},
	})
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	after := notified
	mu.Unlock()
	if after != before {
		t.Errorf("expected no notifications after unsub, got before=%d after=%d", before, after)
	}
}

func TestQueueCancellation(t *testing.T) {
	q := NewQueue(1, nil)
	started := make(chan struct{})

	id := q.Enqueue("test", dummyJob{
		runFn: func(ctx context.Context, progress func(Progress)) (Result, error) {
			close(started)
			<-ctx.Done()
			return Result{}, ctx.Err()
		},
	})

	<-started
	canceled := q.Cancel(id)
	if !canceled {
		t.Fatalf("expected Cancel to succeed")
	}

	// Wait for status update
	var rec JobRecord
	for i := 0; i < 50; i++ {
		time.Sleep(10 * time.Millisecond)
		r, ok := q.GetRecord(id)
		if ok && r.Status == StatusCanceled {
			rec = r
			break
		}
	}

	if rec.Status != StatusCanceled {
		t.Fatalf("expected job StatusCanceled, got %v", rec.Status)
	}
}

func TestQueueError(t *testing.T) {
	q := NewQueue(1, nil)
	expectedErr := errors.New("simulated error")

	id := q.Enqueue("test", dummyJob{
		runFn: func(ctx context.Context, progress func(Progress)) (Result, error) {
			return Result{}, expectedErr
		},
	})

	var rec JobRecord
	for i := 0; i < 50; i++ {
		time.Sleep(10 * time.Millisecond)
		r, ok := q.GetRecord(id)
		if ok && r.Status == StatusFailed {
			rec = r
			break
		}
	}

	if rec.Status != StatusFailed {
		t.Fatalf("expected job StatusFailed, got %v", rec.Status)
	}
	if rec.Error != expectedErr.Error() {
		t.Errorf("expected error %q, got %q", expectedErr.Error(), rec.Error)
	}
}

func TestQueueGetRecordConcurrentWithProgressAndImmutability(t *testing.T) {
	q := NewQueue(1, nil)
	done := make(chan struct{})
	id := q.Enqueue("test", dummyJob{
		runFn: func(ctx context.Context, progress func(Progress)) (Result, error) {
			for i := 0; i < 250; i++ {
				progress(Progress{
					Done:    float64(i + 1),
					Total:   250,
					LogLine: fmt.Sprintf("line-%d", i),
				})
			}
			close(done)
			return Result{Outputs: []string{"/out/a"}, Summary: "ok"}, nil
		},
	})

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			rec, ok := q.GetRecord(id)
			if ok {
				if len(rec.Logs) > 0 {
					rec.Logs[0] = "mutated"
				}
				if len(rec.Result.Outputs) > 0 {
					rec.Result.Outputs[0] = "mutated"
				}
				if rec.EndedAt != nil {
					*rec.EndedAt = time.Time{}
				}
				if rec.Status == StatusSucceeded {
					return
				}
			}
			select {
			case <-done:
				// keep polling until StatusSucceeded
			default:
			}
			time.Sleep(time.Millisecond)
		}
	}()

	wg.Wait()

	finalRec, ok := q.GetRecord(id)
	if !ok || finalRec.Status != StatusSucceeded {
		t.Fatalf("expected StatusSucceeded, got %+v", finalRec)
	}
	if len(finalRec.Logs) != 200 {
		t.Fatalf("expected 200 capped logs, got %d", len(finalRec.Logs))
	}
	if finalRec.Logs[0] != "line-50" {
		t.Fatalf("expected first retained log line-50, got %q", finalRec.Logs[0])
	}
	if len(finalRec.Result.Outputs) != 1 || finalRec.Result.Outputs[0] != "/out/a" {
		t.Fatalf("expected unmutated outputs, got %+v", finalRec.Result.Outputs)
	}
}

func TestQueueSubscriberCallsGetRecordWithoutDeadlock(t *testing.T) {
	q := NewQueue(1, nil)
	var jobID atomic.Value
	seen := make(chan JobStatus, 10)
	unsub := q.Subscribe(func() {
		v := jobID.Load()
		if v == nil {
			return
		}
		if rec, ok := q.GetRecord(v.(JobID)); ok {
			select {
			case seen <- rec.Status:
			default:
			}
		}
	})
	defer unsub()

	ready := make(chan struct{})
	id := q.Enqueue("test", dummyJob{
		runFn: func(ctx context.Context, progress func(Progress)) (Result, error) {
			<-ready
			progress(Progress{Done: 1, Total: 2, LogLine: "step"})
			return Result{Summary: "done"}, nil
		},
	})
	jobID.Store(id)
	close(ready)

	deadline := time.After(2 * time.Second)
	for {
		select {
		case st := <-seen:
			if st == StatusSucceeded {
				return
			}
		case <-deadline:
			t.Fatal("timed out waiting for subscriber to observe StatusSucceeded")
		}
	}
}

func TestQueueTerminalOnlyEviction(t *testing.T) {
	q := NewQueue(2, nil)
	q.maxHistory = 2

	release := make(chan struct{})
	running1 := q.Enqueue("t1", dummyJob{
		runFn: func(ctx context.Context, progress func(Progress)) (Result, error) {
			<-release
			return Result{Summary: "1"}, nil
		},
	})
	running2 := q.Enqueue("t2", dummyJob{
		runFn: func(ctx context.Context, progress func(Progress)) (Result, error) {
			<-release
			return Result{Summary: "2"}, nil
		},
	})
	// Third job is queued; none of the 3 are terminal so none should be evicted.
	queued3 := q.Enqueue("t3", dummyJob{
		runFn: func(ctx context.Context, progress func(Progress)) (Result, error) {
			return Result{Summary: "3"}, nil
		},
	})

	for _, id := range []JobID{running1, running2, queued3} {
		if _, ok := q.GetRecord(id); !ok {
			t.Fatalf("expected non-terminal job %s to be retained", id)
		}
	}

	close(release)
	for _, id := range []JobID{running1, running2, queued3} {
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if rec, ok := q.GetRecord(id); ok && rec.Status == StatusSucceeded {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
	}

	// Enqueue another job; now terminal jobs should be evicted down to maxHistory.
	fourth := q.Enqueue("t4", dummyJob{
		runFn: func(ctx context.Context, progress func(Progress)) (Result, error) {
			return Result{Summary: "4"}, nil
		},
	})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if rec, ok := q.GetRecord(fourth); ok && rec.Status == StatusSucceeded {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	if _, ok := q.GetRecord(running1); ok {
		t.Fatalf("expected oldest terminal job %s to be evicted", running1)
	}
}

func TestQueuePanicSlotRecovery(t *testing.T) {
	q := NewQueue(1, nil)

	panicID := q.Enqueue("panic", dummyJob{
		runFn: func(ctx context.Context, progress func(Progress)) (Result, error) {
			panic("boom")
		},
	})
	nextID := q.Enqueue("next", dummyJob{
		runFn: func(ctx context.Context, progress func(Progress)) (Result, error) {
			return Result{Summary: "recovered"}, nil
		},
	})

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		r1, ok1 := q.GetRecord(panicID)
		r2, ok2 := q.GetRecord(nextID)
		if ok1 && ok2 && r1.Status == StatusFailed && r2.Status == StatusSucceeded {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}

	r1, _ := q.GetRecord(panicID)
	r2, _ := q.GetRecord(nextID)
	t.Fatalf("expected panic job Failed and next job Succeeded, got panic=%v (%s) next=%v", r1.Status, r1.Error, r2.Status)
}
