package remote

import (
	"errors"
	"fmt"
	"time"
)

// batch is the request being built by the worker.
type batch struct {
	pieces []piece
	bytes  int
}

// run is the worker: it moves queued events into batches and sends a batch when it is full,
// when Interval has passed since its first event, on Flush and on Close.
func (o *Output) run() {
	defer close(o.done)
	var current batch
	var timer *time.Timer
	var timerC <-chan time.Time
	stopTimer := func() {
		if timer != nil {
			timer.Stop()
			timer, timerC = nil, nil
		}
	}
	for {
		select {
		case <-o.wake:
			if o.pull(&current, stopTimer) && timer == nil {
				timer = time.NewTimer(o.cfg.Interval)
				timerC = timer.C
			}
		case <-timerC:
			timer, timerC = nil, nil
			o.send(&current)
		case reply := <-o.flushes:
			stopTimer()
			o.drain(&current)
			close(reply)
		case <-o.stopping:
			stopTimer()
			o.drain(&current)
			o.dropRemaining(&current)
			return
		}
	}
}

// pull moves every queued event into current, sending current whenever it is full. It
// reports whether events are left waiting for the interval.
func (o *Output) pull(current *batch, resetTimer func()) bool {
	for {
		entry, ok := o.pop()
		if !ok {
			return len(current.pieces) > 0
		}
		item := o.encoder.piece(entry)
		if len(current.pieces) > 0 && current.bytes+item.size > o.cfg.MaxBytes {
			o.send(current)
			resetTimer()
		}
		current.pieces = append(current.pieces, item)
		current.bytes += item.size
		if len(current.pieces) >= o.cfg.MaxItems || current.bytes >= o.cfg.MaxBytes {
			o.send(current)
			resetTimer()
		}
	}
}

// drain sends everything queued, in full batches, until the queue is empty or the output is
// canceled.
func (o *Output) drain(current *batch) {
	for o.ctx.Err() == nil {
		o.pull(current, func() {})
		if len(current.pieces) == 0 {
			return
		}
		o.send(current)
	}
}

// dropRemaining counts as dropped what Close could not send.
func (o *Output) dropRemaining(current *batch) {
	left := len(current.pieces)
	current.pieces, current.bytes = nil, 0
	for {
		if _, ok := o.pop(); !ok {
			break
		}
		left++
	}
	o.dropped.Add(uint64(left))
	o.pending.Add(-int64(left))
}

// send delivers current and resets it, updating the counters.
func (o *Output) send(current *batch) {
	pieces := current.pieces
	current.pieces, current.bytes = nil, 0
	if len(pieces) == 0 {
		return
	}
	count := uint64(len(pieces))
	defer o.pending.Add(-int64(count))
	body, err := o.encoder.body(pieces)
	if err != nil {
		o.failed.Add(count)
		o.report(err)
		return
	}
	rejected, err := o.deliver(body)
	switch {
	case err == nil:
		if rejected > count {
			rejected = count
		}
		o.sent.Add(count - rejected)
		o.dropped.Add(rejected)
		o.failing = false
	case errors.Is(err, errCanceled):
		o.dropped.Add(count)
	default:
		o.failed.Add(count)
		o.report(err)
	}
}

// report passes the first error of a failure streak to cfg.Report.
func (o *Output) report(err error) {
	if o.failing {
		return
	}
	o.failing = true
	if o.cfg.Report != nil {
		o.cfg.Report(fmt.Sprintf("remote output %s: %v", o.cfg.Name, err))
	}
}
