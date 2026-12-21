package vloggo

import (
	"context"
	"errors"

	"github.com/vinialx/vloggo-go/v3/internal/file"
	"github.com/vinialx/vloggo-go/v3/internal/format"
	"github.com/vinialx/vloggo-go/v3/internal/remote"
)

// Update applies opts to the current configuration. An invalid result returns an error and
// leaves the logger unchanged. Events already being written finish with the old outputs; the
// notification throttle state is kept.
func (l *Logger) Update(opts ...Option) error {
	if l == nil || l.state == nil {
		return errors.New("logger is not initialized")
	}
	state := l.state
	state.mu.Lock()
	if state.closed {
		state.mu.Unlock()
		return errors.New("logger is closed")
	}
	next := state.settings.clone()
	for _, option := range opts {
		if option != nil {
			option(&next)
		}
	}
	resolved, issue, err := resolve(next)
	if err != nil {
		state.mu.Unlock()
		return err
	}
	cfg := resolved.cfg
	remotes, retired, replaced := state.remotes, []*remote.Output(nil), false
	if !sameRemotes(state.settings.cfg, cfg) {
		started, err := startRemotes(cfg, state.reportRemote)
		if err != nil {
			state.mu.Unlock()
			return err
		}
		remotes, retired, replaced = started, state.remotes, true
	}
	if err := state.email.UpdateConfig(emailConfig(cfg)); err != nil {
		state.mu.Unlock()
		if replaced {
			_ = closeRemotes(context.Background(), remotes)
		}
		return err
	}
	newFile := file.New(fileConfig(cfg))
	if err := newFile.Initialize(); err != nil {
		diagnostic(cfg, "FILE_INIT", err.Error())
	}
	previous, previousCfg := state.file, state.settings.cfg
	state.settings, state.issue = resolved, issue
	state.file = &fileGeneration{service: newFile}
	state.format = format.New(cfg.Client, cfg.Format.Timezone)
	state.remotes = remotes
	state.mu.Unlock()
	go func() {
		previous.pending.Wait()
		_ = previous.service.Close()
	}()
	retireRemotes(retired, previousCfg)
	state.reportSMTPIssue()
	return nil
}

// Flush waits for the events already accepted, applies file retention and sends everything
// the remote outputs hold, ignoring their batch interval. It returns ctx.Err() if ctx ends
// first; the remote outputs keep sending.
func (l *Logger) Flush(ctx context.Context) error {
	if l == nil || l.state == nil {
		return errors.New("logger is not initialized")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	state := l.state
	state.mu.Lock()
	done := state.idleLocked()
	state.mu.Unlock()
	select {
	case <-done:
	case <-ctx.Done():
		return ctx.Err()
	}
	state.mu.Lock()
	fileGen, remotes := state.file, state.remotes
	state.mu.Unlock()
	return errors.Join(fileGen.service.Flush(), flushRemotes(ctx, remotes))
}

// Close rejects new events, waits for the events in flight, sends what the remote outputs
// hold and releases the files. Calling it again returns the first result. If ctx ends first,
// Close returns ctx.Err(); the events the remote outputs still hold are counted as dropped
// and the files are released in the background.
func (l *Logger) Close(ctx context.Context) error {
	if l == nil || l.state == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	state := l.state
	state.mu.Lock()
	if !state.closeStarted {
		state.closed, state.closeStarted = true, true
		state.closeDone = make(chan struct{})
		fileGen, notifier, remotes := state.file, state.email, state.remotes
		idle := state.idleLocked()
		go func() {
			select {
			case <-idle:
			case <-ctx.Done():
			}
			remoteErr := closeRemotes(ctx, remotes)
			<-idle
			err := errors.Join(remoteErr, notifier.Close(), fileGen.service.Close())
			state.mu.Lock()
			state.closeErr = err
			close(state.closeDone)
			state.mu.Unlock()
		}()
	}
	done := state.closeDone
	state.mu.Unlock()
	select {
	case <-done:
		state.mu.Lock()
		defer state.mu.Unlock()
		return state.closeErr
	case <-ctx.Done():
		return ctx.Err()
	}
}

// beginLocked registers one event in flight. The caller must hold state.mu.
func (state *loggerState) beginLocked() {
	if state.inflight == 0 {
		state.idle = make(chan struct{})
	}
	state.inflight++
}

// end unregisters one event in flight.
func (state *loggerState) end() {
	state.mu.Lock()
	defer state.mu.Unlock()
	state.inflight--
	if state.inflight == 0 {
		close(state.idle)
	}
}

// idleLocked returns a channel closed once no event is in flight. The caller must hold state.mu.
func (state *loggerState) idleLocked() <-chan struct{} {
	if state.inflight == 0 {
		done := make(chan struct{})
		close(done)
		return done
	}
	return state.idle
}
