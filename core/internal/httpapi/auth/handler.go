package auth

import (
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/secure"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
)

type Handler struct {
	Pool     *pgxpool.Pool
	Identity *identity.System
	Jobs     *river.Client[pgx.Tx]
	GitHub   *github.Client
	Keyring  *secure.Keyring
	Cfg      *config.Config
	Log      *slog.Logger
	Now      func() time.Time
}
