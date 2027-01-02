package scores

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/scorer"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
)

var errScoresPending = errors.New("current score snapshot is pending")

// scoringInputRetryAfter is the advised wait after another change held the organization's scoring input.
const scoringInputRetryAfter = 5 * time.Second

// rateLimitedError means the caller spent its allowance of new score calculations.
type rateLimitedError struct{ retry time.Duration }

func (e *rateLimitedError) Error() string { return "score calculation rate limited" }

func (s *Handler) scoreError(w http.ResponseWriter, r *http.Request, err error) {
	if limited, ok := errors.AsType[*rateLimitedError](err); ok {
		w.Header().Set("Retry-After", strconv.Itoa(max(1, int((limited.retry+time.Second-1)/time.Second))))
		response.Error(w, r, http.StatusTooManyRequests, "score_rate_limited", "too many score calculations; retry shortly")
		return
	}
	switch {
	case errors.Is(err, store.ErrScoringInputBusy):
		w.Header().Set("Retry-After", strconv.Itoa(int(scoringInputRetryAfter/time.Second)))
		response.Error(w, r, http.StatusServiceUnavailable, "scoring_input_busy", "another change to this organization's scores is in progress; retry shortly")
	case errors.Is(err, errScoresPending):
		response.Error(w, r, http.StatusServiceUnavailable, "scores_pending", "the current scores are not ready")
	case errors.Is(err, store.ErrNotFound):
		response.Error(w, r, http.StatusNotFound, "organization_not_found", "organization not found")
	case errors.Is(err, scorer.ErrInputTooLarge), errors.Is(err, scorer.ErrOutputTooLarge):
		response.Error(w, r, http.StatusUnprocessableEntity, "period_too_large", "the selected period holds more activity than one calculation can read or return; choose a shorter period")
	case errors.Is(err, scorer.ErrInvalidQuery):
		response.Error(w, r, http.StatusBadRequest, "invalid_query", "score query is invalid")
	case errors.Is(err, scorer.ErrBusy), errors.Is(err, context.DeadlineExceeded):
		response.Error(w, r, http.StatusServiceUnavailable, "scores_busy", "score calculation is busy; try again")
	case errors.Is(err, scores.ErrStaleGeneration):
		response.Error(w, r, http.StatusConflict, "scores_changed", "scores changed during this request; retry against the current generation")
	case errors.Is(err, scores.ErrPresetLimit):
		response.Error(w, r, http.StatusConflict, "preset_limit", "this organization has too many presets")
	default:
		response.InternalError(s.Log, w, r, err)
	}
}
