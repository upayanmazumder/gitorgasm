package execution

import (
	"errors"

	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
)

// RetryDecision delays rate limits, stops on permission errors, and otherwise lets River back off.
func RetryDecision(err error) error {
	var apiErr *github.APIError
	if !errors.As(err, &apiErr) {
		return err
	}
	switch apiErr.Kind {
	case github.KindRateLimited:
		return river.JobSnooze(apiErr.RetryAfter)
	case github.KindUnauthorized, github.KindForbidden, github.KindInvalid:
		return river.JobCancel(err)
	default:
		return err
	}
}

type loggedCancel struct{ error }

func (e loggedCancel) Unwrap() error { return e.error }

// LoggedCancel cancels the job like river.JobCancel for a worker that already logged why, so no second line is written.
func LoggedCancel(err error) error { return river.JobCancel(loggedCancel{err}) }

// CancelLogged reports whether err is a cancel from LoggedCancel.
func CancelLogged(err error) bool {
	_, ok := errors.AsType[loggedCancel](err)
	return ok
}
