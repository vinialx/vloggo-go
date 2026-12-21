package vloggo

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"sync"

	"github.com/vinialx/vloggo-go/v3/internal/remote"
)

// RemoteStats counts the events of one remote output since it started. Outputs replaced by
// [Logger.Update] start again from zero.
type RemoteStats struct {
	// Name is [RemoteOutput.Name].
	Name string
	// Sent counts events the receiver accepted.
	Sent uint64
	// Dropped counts events discarded because the queue was full, rejected by an OTLP
	// partial success, or still queued when Close reached its deadline.
	Dropped uint64
	// Failed counts events in batches the receiver refused with a final answer (a 4xx other
	// than 429) or that ran out of attempts.
	Failed uint64
	// Queued is the number of events waiting to be sent.
	Queued int
}

// Stats returns the counters of each remote output, in configuration order. It returns nil
// when there is none.
func (l *Logger) Stats() []RemoteStats {
	if l == nil || l.state == nil {
		return nil
	}
	l.state.mu.Lock()
	outputs := l.state.remotes
	l.state.mu.Unlock()
	if len(outputs) == 0 {
		return nil
	}
	result := make([]RemoteStats, 0, len(outputs))
	for _, output := range outputs {
		stats := output.Stats()
		result = append(result, RemoteStats{
			Name: stats.Name, Sent: stats.Sent, Dropped: stats.Dropped, Failed: stats.Failed, Queued: stats.Queued,
		})
	}
	return result
}

// startRemotes starts one sender per remote output of cfg. report receives send failures; it
// writes to the console only, never to a remote output.
func startRemotes(cfg Config, report func(string)) ([]*remote.Output, error) {
	outputs := make([]*remote.Output, 0, len(cfg.RemoteOutputs))
	for _, output := range cfg.RemoteOutputs {
		resource := maps.Clone(output.Resource)
		if resource == nil {
			resource = map[string]string{}
		}
		if _, ok := resource["service.name"]; !ok {
			resource["service.name"] = cfg.Client
		}
		sender, err := remote.New(remote.Config{
			Name: output.Name, URL: output.URL, Format: string(output.Format), Headers: maps.Clone(output.Headers),
			Timeout:  output.Timeout,
			MaxItems: output.Batch.MaxItems, MaxBytes: output.Batch.MaxBytes, Interval: output.Batch.Interval,
			MaxAttempts: output.Retry.MaxAttempts, MinBackoff: output.Retry.MinBackoff, MaxBackoff: output.Retry.MaxBackoff,
			QueueSize: output.QueueSize, Gzip: output.Gzip, Resource: resource,
			Report: report,
		})
		if err != nil {
			_ = closeRemotes(context.Background(), outputs)
			return nil, err
		}
		outputs = append(outputs, sender)
	}
	return outputs, nil
}

// reportRemote writes a remote send failure with the current console settings.
func (state *loggerState) reportRemote(message string) {
	state.mu.Lock()
	cfg := state.settings.cfg.clone()
	state.mu.Unlock()
	diagnostic(cfg, "REMOTE_SEND", message)
}

// sameRemotes reports whether next keeps the remote outputs of previous, so Update can keep
// their queues and counters.
func sameRemotes(previous, next Config) bool {
	return previous.Client == next.Client && reflect.DeepEqual(previous.RemoteOutputs, next.RemoteOutputs)
}

// eachRemote runs action on every output concurrently, so a slow receiver does not use up the
// deadline of the others, and joins the errors.
func eachRemote(outputs []*remote.Output, action func(*remote.Output) error) error {
	errs := make([]error, len(outputs))
	var group sync.WaitGroup
	for index, output := range outputs {
		group.Go(func() { errs[index] = action(output) })
	}
	group.Wait()
	return errors.Join(errs...)
}

func flushRemotes(ctx context.Context, outputs []*remote.Output) error {
	return eachRemote(outputs, func(output *remote.Output) error { return output.Flush(ctx) })
}

func closeRemotes(ctx context.Context, outputs []*remote.Output) error {
	return eachRemote(outputs, func(output *remote.Output) error { return output.Close(ctx) })
}

// retireRemotes closes outputs replaced by Update in the background, giving them the time of
// their retries to send what they hold.
func retireRemotes(outputs []*remote.Output, cfg Config) {
	if len(outputs) == 0 {
		return
	}
	grace := DefaultRemoteTimeout
	for _, output := range cfg.RemoteOutputs {
		grace = max(grace, output.Timeout+output.Retry.MaxBackoff)
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), grace)
		defer cancel()
		_ = closeRemotes(ctx, outputs)
	}()
}
