package urltest

import (
	"fmt"
	"time"
)

// The stages of a URL test, named in its errors: a timeout alone did not say where the test
// stopped, and on a phone the error is all there is to go by.
const (
	StageDial          = "dial"                           // the dial through the outbound: DNS and the TCP handshake
	StageFirstRequest  = "first request"                  // TLS and the first HEAD; a tunnel's own handshake happens here too
	StageSecondRequest = "second request (unified delay)" // the HEAD timed with unified delay
)

// StageError is the error of a URL test at one of its stages, with the time since the test began.
// It unwraps to the error of the stage, so a deadline is still context.DeadlineExceeded.
type StageError struct {
	Stage string
	After time.Duration
	Err   error
}

func (e *StageError) Error() string {
	return fmt.Sprint(e.Stage, " after ", e.After.Round(10*time.Millisecond), ": ", e.Err)
}

func (e *StageError) Unwrap() error {
	return e.Err
}

// stageError is err at stage, nil when err is.
func stageError(stage string, begun time.Time, err error) error {
	if err == nil {
		return nil
	}
	return &StageError{Stage: stage, After: time.Since(begun), Err: err}
}
