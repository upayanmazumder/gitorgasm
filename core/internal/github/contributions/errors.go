package contributions

import "fmt"

// InvalidObjectError reports a GitHub answer that cannot describe a valid object of the claimed source.
// Reading the same revision again gives the same answer, so callers need not retry it at once.
type InvalidObjectError struct{ msg string }

func (e *InvalidObjectError) Error() string { return e.msg }

func invalidf(format string, args ...any) error {
	return &InvalidObjectError{msg: fmt.Sprintf(format, args...)}
}

// CheckpointError reports a stored cursor that cannot resume; a clean cursor can recover.
type CheckpointError struct{ msg string }

func (e *CheckpointError) Error() string { return e.msg }

func checkpointf(format string, args ...any) error {
	return &CheckpointError{msg: fmt.Sprintf(format, args...)}
}
