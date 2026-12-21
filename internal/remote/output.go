package remote

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vinialx/vloggo-go/v3/internal/record"
)

// Config is one validated remote output with its defaults applied.
type Config struct {
	Name        string
	URL         string
	Format      string
	Headers     map[string]string
	Timeout     time.Duration
	MaxItems    int
	MaxBytes    int
	Interval    time.Duration
	MaxAttempts int
	MinBackoff  time.Duration
	MaxBackoff  time.Duration
	QueueSize   int
	Gzip        bool
	// Resource holds the OTLP resource attributes, service.name included.
	Resource map[string]string
	// Report receives the first failure of each failure streak. It must not log through this
	// output. Nil discards reports.
	Report func(message string)
}

// Stats counts the events of one output since it started.
type Stats struct {
	Name string
	// Sent counts events the receiver accepted.
	Sent uint64
	// Dropped counts events discarded by a full queue, rejected in an OTLP partial success,
	// or left when Close reached its deadline.
	Dropped uint64
	// Failed counts events of batches refused with a final answer or out of attempts.
	Failed uint64
	// Queued is the number of events waiting, including those in the batch being built.
	Queued int
}

// Output queues events and sends them in batches from its own goroutine.
type Output struct {
	cfg     Config
	encoder *encoder
	client  *http.Client

	mu      sync.Mutex
	queue   ring
	closed  bool
	pending atomic.Int64 // events pulled by the worker and not yet counted

	sent, dropped, failed atomic.Uint64
	failing               bool // worker only: inside a failure streak

	wake     chan struct{}
	flushes  chan chan struct{}
	stopping chan struct{}
	done     chan struct{}
	ctx      context.Context
	cancel   context.CancelFunc
	stopOnce sync.Once
}

// New starts the worker of cfg.
func New(cfg Config) (*Output, error) {
	enc, err := newEncoder(cfg.Format, cfg.Resource)
	if err != nil {
		return nil, err
	}
	if cfg.QueueSize < 1 || cfg.MaxItems < 1 || cfg.MaxBytes < 1 || cfg.MaxAttempts < 1 {
		return nil, errors.New("remote output limits must be positive")
	}
	ctx, cancel := context.WithCancel(context.Background())
	output := &Output{
		cfg: cfg, encoder: enc,
		// Redirects are answers, not followed: custom token headers must not reach another host.
		client: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
		queue:    newRing(cfg.QueueSize),
		wake:     make(chan struct{}, 1),
		flushes:  make(chan chan struct{}),
		stopping: make(chan struct{}),
		done:     make(chan struct{}),
		ctx:      ctx, cancel: cancel,
	}
	go output.run()
	return output, nil
}

// Enqueue adds entry without blocking. When the queue is full the oldest event is dropped.
// After Close it does nothing.
func (o *Output) Enqueue(entry record.Entry) {
	o.mu.Lock()
	if o.closed {
		o.mu.Unlock()
		return
	}
	if o.queue.push(entry) {
		o.dropped.Add(1)
	}
	o.mu.Unlock()
	select {
	case o.wake <- struct{}{}:
	default:
	}
}

// Flush sends every queued event, ignoring the batch interval. It returns ctx.Err() if ctx
// ends first; the sending continues.
func (o *Output) Flush(ctx context.Context) error {
	reply := make(chan struct{})
	select {
	case o.flushes <- reply:
	case <-o.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-reply:
		return nil
	case <-o.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Close stops accepting events and sends what is queued until ctx ends. Events left then are
// counted as dropped and Close returns ctx.Err().
func (o *Output) Close(ctx context.Context) error {
	o.mu.Lock()
	o.closed = true
	o.mu.Unlock()
	o.stopOnce.Do(func() { close(o.stopping) })
	select {
	case <-o.done:
		return nil
	case <-ctx.Done():
		o.cancel()
		<-o.done
		return ctx.Err()
	}
}

// Stats returns the counters.
func (o *Output) Stats() Stats {
	o.mu.Lock()
	queued := o.queue.count
	o.mu.Unlock()
	return Stats{
		Name: o.cfg.Name, Sent: o.sent.Load(), Dropped: o.dropped.Load(), Failed: o.failed.Load(),
		Queued: queued + int(o.pending.Load()),
	}
}

// pop removes the oldest queued event.
func (o *Output) pop() (record.Entry, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	entry, ok := o.queue.pop()
	if ok {
		o.pending.Add(1)
	}
	return entry, ok
}

// ring is a fixed-size FIFO.
type ring struct {
	items []record.Entry
	head  int
	count int
}

func newRing(size int) ring {
	return ring{items: make([]record.Entry, size)}
}

// push appends entry and reports whether the oldest event was overwritten.
func (r *ring) push(entry record.Entry) bool {
	if r.count == len(r.items) {
		r.items[r.head] = entry
		r.head = (r.head + 1) % len(r.items)
		return true
	}
	r.items[(r.head+r.count)%len(r.items)] = entry
	r.count++
	return false
}

func (r *ring) pop() (record.Entry, bool) {
	if r.count == 0 {
		return record.Entry{}, false
	}
	entry := r.items[r.head]
	r.items[r.head] = record.Entry{}
	r.head = (r.head + 1) % len(r.items)
	r.count--
	return entry, true
}
