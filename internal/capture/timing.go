// 仕様: docs/spec/capture-performance.md
package capture

import "time"

// Timing is delivered synchronously only when a caller opts into measurement.
// Compare.At is the observation time; save.At is successful persistence completion.
type Timing struct {
	Failed              bool
	Stage               string
	At                  time.Time
	Duration            time.Duration
	Sequence            uint64
	Changed, Comparable bool
	// Acquisition start is known only for Android; ReceivedAt is publication time.
	RequestedAt, ReceivedAt time.Time
	Skipped, Rejected       uint64
}

func (e *Engine) traceStart() time.Time {
	if e.Trace != nil {
		return time.Now()
	}
	return time.Time{}
}
func (e *Engine) trace(event Timing) {
	if e.Trace != nil {
		e.Trace(event)
	}
}
