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

// ParentRepositoryError reports a comment whose issue or pull request, or an issue itself, is not shown to be in the claimed repository.
// Moved is set only when GitHub showed the parent in another repository by its ID; otherwise ownership is unknown.
type ParentRepositoryError struct {
	Scope string
	Moved bool
	// Hidden marks a move to a repository that GitHub does not show to this installation.
	Hidden bool
}

func (e *ParentRepositoryError) Error() string {
	if e.Moved {
		return "github contributions: source " + e.Scope + " belongs to another repository"
	}
	return "github contributions: source " + e.Scope + " has an unverified parent repository"
}
