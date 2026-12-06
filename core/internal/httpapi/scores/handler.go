package scores

import (
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/scorer"
	"github.com/upayanmazumder/gitorgasm/core/internal/secure"
)

type Handler struct {
	Pool             *pgxpool.Pool
	Jobs             *river.Client[pgx.Tx]
	GitHub           *github.Client
	Keyring          *secure.Keyring
	TokenRefreshSkew time.Duration
	Scorer           *scorer.Runner
	Runs             *ScoreGuard
	Log              *slog.Logger
	Now              func() time.Time
}
