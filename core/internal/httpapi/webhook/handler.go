package webhook

import (
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/webhooks"
)

type Handler struct {
	Deliveries *webhooks.System
	Jobs       *river.Client[pgx.Tx]
	Cfg        *config.Config
	Log        *slog.Logger

	bodyTimeout time.Duration // zero means webhookBodyTimeout; tests shorten it
}
