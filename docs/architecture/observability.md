# Observability

Status date: 2026-10-26. Labels: **Verified** (with source), **Assumption**, **Decision**, **Alternative considered**, **Planned**.

Scope: the Go core in `core`. The cluster stack is plain Prometheus with pod-annotation scrape, Grafana, Loki, and Promtail. There is no Tempo and no Prometheus Operator (**Verified** `docs/architecture/cluster-audit.md` §3).

## 1. Logs

**Verified** (`internal/obs/obs.go` `NewLogger`): `log/slog` JSON handler to stdout, level `info`. Every record has these fields:

| Field                  | Source                                                                                                                 | Example                    |
| ---------------------- | ---------------------------------------------------------------------------------------------------------------------- | -------------------------- |
| `time`, `level`, `msg` | slog                                                                                                                   | `"msg":"request"`          |
| `service`              | constant                                                                                                               | `gitorgasm`                |
| `component`            | process role (`os.Args[1]`)                                                                                            | `api`, `worker`, `migrate` |
| `app_version`          | build flag `-X main.version`, attached by `obs.NewLogger(role).With("app_version", version)` (`cmd/gitorgasm/main.go`) | commit SHA, `dev` locally  |
| `trace_id`, `span_id`  | added by `traceHandler` when the context has a valid span                                                              | 32 / 16 hex chars          |

Access log (**Verified** `internal/httpapi/middleware/observability` `AccessLog`): one `info` record `request` per request with `method`, `route` (the `net/http` pattern, for example `GET /v1/organizations/{login}/repositories`, or `unmatched`), `status`, `duration_ms`, `request_id`. `/healthz` and `/readyz` are not logged. Errors: `request failed` with `error`, `route`, `request_id` (`response.InternalError`). Panics: `panic` with `value` and `stack` (`observability.Recoverer`).

### Request ids

**Verified** (`httpapi/middleware/observability` `RequestID`): the API accepts an inbound `X-Request-Id` only if it matches `^[A-Za-z0-9._-]{8,64}$`. Otherwise it generates a 22-character random id. It echoes the id in the `X-Request-Id` response header. The error body carries it as `error.request_id`. A user can quote this id. An operator then finds the log line in Loki.

### Tenant-safe diagnostics

**Decision** (rules for all new code):

1. Never log tokens, cookies, session ids, `code`, `state`, PKCE verifiers, private keys, webhook secrets, or `Authorization` headers.
2. Never log webhook payloads or GitHub response bodies. Raw webhook bodies live only in `webhook_deliveries`.
3. Log ids, not names: installation id, internal user id, GitHub delivery id, River job id. **Verified**: the access log uses the route pattern, not the raw path, so organization logins in the URL path do not reach the `route` field. Current code does not log repository names.
4. Log the error kind and HTTP status of GitHub failures, not the GitHub message body.

**Assumption**: `tenancy.SyncFinished` stores `err.Error()` in `sync_state` (`internal/jobs/sync`). River also stores job errors in `river_job.errors`. Review the `github.APIError` string format in Stage 2 so it carries no token or private repository name.

## 2. Metrics

**Verified** (`internal/obs/obs.go` `MetricsServer`): `/metrics` is served on `METRICS_ADDR` (default `:9090`) by `promhttp.Handler()`. This port is separate from the API port and is not routed by the Ingress. The default Go and process collectors are registered.

| Metric                                    | Type                           | Labels                                               | Source              |
| ----------------------------------------- | ------------------------------ | ---------------------------------------------------- | ------------------- |
| `gitorgasm_http_requests_total`           | counter                        | `route`, `method`, `status`                          | `httpapi/middleware/observability` |
| `gitorgasm_http_request_duration_seconds` | histogram, buckets 5 ms to 5 s | `route`                                              | `httpapi/middleware/observability` |
| `gitorgasm_github_requests_total`         | counter                        | `operation`, `status` (`2xx`, `4xx`, `5xx`, `error`) | `github/transport.go` |
| `gitorgasm_github_rate_limit_remaining`   | gauge                          | `credential` (credential kind, not per installation), `resource` (`core`, `graphql`, `other`) | `github/transport.go` |
| `go_*`, `process_*`                       | default collectors             | none                                                 | `client_golang`     |

**Decision**: label values stay bounded. Use the route pattern, never the raw path. Never use installation ids, user ids, or logins as labels. Per-tenant detail goes to logs and to the `sync_state` table.

**Limitation (Verified)**: the rate-limit gauge holds the last observed value for a credential kind and rate-limit resource. With several installations it mixes values. It is a coarse signal. Per-installation budgets are visible in logs only. The `resource` label comes from the `x-ratelimit-resource` response header. A missing header counts as `core`.

The worker exports queue metrics without installation labels.

- `gitorgasm_jobs_total{kind,queue,outcome}` counts observed attempts.
- `gitorgasm_job_run_duration_seconds{kind,queue,outcome}` measures job execution time.
- `gitorgasm_job_queue_wait_duration_seconds{kind,queue,outcome}` measures wait time for observed attempts.
- `gitorgasm_jobs_available{kind,queue}` counts available jobs.
- `gitorgasm_job_oldest_due_age_seconds{queue}` includes available jobs and overdue scheduled jobs or retries.
- `gitorgasm_installation_sync_oldest_age_seconds` measures time since the oldest successful metadata sync. For an installation that never synced, it uses the creation time.
- `gitorgasm_ingestion_oldest_checkpoint_age_seconds` measures the oldest runnable collection checkpoint.
- `gitorgasm_ingestions_stalled` counts runnable collection attempts without a new checkpoint for 15 minutes. It excludes scheduled backoff.
- `gitorgasm_ingestion_idle_runs` counts open collection runs without progress for 6 hours while no collection job of their installation is running: retrying, backed off, discarded or never queued. Each run counts once.
- `gitorgasm_contribution_dirty_sources{state}` counts dirty sources of active installations as `pending` (due now), `backoff` (waiting for a retry after a failure) or `quarantined` (waiting for a new delivery).
- `gitorgasm_contribution_dirty_quarantined_sources{reason}` counts quarantined sources by failure code: `invalid_object` or `other`.
- `gitorgasm_contribution_dirty_oldest_age_seconds{state}` measures, for `pending` and `backoff`, time since the first request of the oldest source in that state. It uses `first_requested_at`, which retries, backoff and worker restarts keep. When a source publishes while a newer delivery waits, the age restarts at the published claim, so it measures unpublished work. `requested_at` moves on every delivery.
- `gitorgasm_job_metrics_last_success_timestamp_seconds` is the time of the last sample in which every queue query succeeded. It is 0 until the first one. The queries run independently: a failed one keeps its own gauges at their last values and stops this timestamp, and the others stay current.

`gitorgasm_jobs_total` has a zero `retryable` and `discarded` series for every job kind on its default queue from worker start, so the first failure after a restart is an increase.

Each failed job attempt is logged once by the worker: `job attempt failed` at warning level, or `job attempt failed; no attempts left` at error level on the last attempt, with `job_kind`, `job_id`, `attempt`, `max_attempts` and a fixed `error_code` (for example `github_unavailable`, `github_not_found`, `database_error`, `timeout`, `internal_error`). GitHub failures add `github_operation` and `github_status`; database failures add `sqlstate`. A canceled job is logged once as `job canceled` at warning level with `job_kind`, `job_id` and the same fixed `error_code`; a worker that already logged why it stopped writes no second line. The error text is not logged; it stays in the job's stored errors. A River rescuer pass that discarded jobs is logged at warning level.

The worker logs a warning when it detects a stall. Check GitHub errors and queue age before intervening. Do not reset saved collection state.

For commit collection cost, divide the rate of `gitorgasm_github_requests_total` by the rate of `gitorgasm_github_commits_processed_total`. Use the operations `graphql/commit-facts`, `repos/get-commit`, and `repos/list-pull-requests-associated-with-commit` in the numerator. Sum each rate across workers first. The ratio includes all association pages and failed HTTP requests. It counts completed commit observations, not unique SHAs.

The collector reads commit statistics and pull request associations for up to 50 commits in one GraphQL query. It uses the REST operations only for a commit that GraphQL cannot answer completely. `gitorgasm_github_commit_associations_total{source}` counts resolved associations by source, `graphql` or `rest`. A high `rest` share means that GraphQL often cannot answer a commit completely.

`gitorgasm_github_commit_detail_cache_total{result}` distinguishes memory hits, durable hits, and misses. A resumed association checkpoint keeps its statistics without a lookup. The collector does not reuse mutable pull request associations.

### Scrape configuration

Pod annotations on `api` and `worker` (**Verified** in `deploy/kustomize/base/api.yaml` and `base/worker.yaml`. Cluster convention: `cluster-audit.md` §3, `k8s/monitoring/prometheus-configmap.yaml` lines 56-80):

```yaml
prometheus.io/scrape: 'true'
prometheus.io/port: '9090'
prometheus.io/path: '/metrics'
```

**Verified** (`deploy/kustomize/base/networkpolicies.yaml`): the NetworkPolicy `metrics-ingress` allows TCP 9090 to `api` and `worker` from namespace `monitoring`. The Ingress does not route port 9090 or the health paths (`deployment-topology.md` §2).

## 3. Traces

**Verified** (`obs.InitTracing`, `server.go` `Handler`, `github/client.go`):

- W3C `traceparent` and `baggage` propagation (`propagation.TraceContext{}`, `propagation.Baggage{}`).
- Server spans by `otelhttp.NewHandler` for each request. Client spans by `otelhttp.NewTransport` for each GitHub call. The trace context therefore flows from the API request to the GitHub request.
- Service name `gitorgasm-api` or `gitorgasm-worker`.
- Export over OTLP/HTTP only when `OTEL_EXPORTER_OTLP_ENDPOINT` is set. Without it, spans are still created, so `trace_id` reaches logs.

**Limitation**: the trace does not cross the River queue. A sync job started by `POST /v1/organizations/{login}/sync` has a new trace. **Planned** (Stage 4): store `traceparent` in job metadata at insert and start the job span as a link.

**Decision**: no trace backend now. Tempo is not in the cluster and costs memory. **Planned** (Stage 6): evaluate Tempo in single-binary mode, or Grafana Cloud free tier, behind the existing env variable.

## 4. Health and readiness

| Endpoint       | Process                     | Meaning                                               | Source                                       |
| -------------- | --------------------------- | ----------------------------------------------------- | -------------------------------------------- |
| `GET /healthz` | api `:8080`, worker `:9090` | process is up. No dependency checks. Use for liveness | **Verified** `server.go` `healthz`, `obs.go` |
| `GET /readyz`  | api `:8080`, worker `:9090` | PostgreSQL answers `Ping` within 2 s. 503 otherwise   | **Verified** `server.go` `readyz`, `obs.go`  |

**Decision**: liveness never checks Postgres or GitHub. A database outage must not restart every pod in a loop. Readiness removes the api pod from the Service during a database outage. GitHub health is not part of readiness. GitHub failures are handled per job.

**Verified** (probe settings, `deploy/kustomize/base/api.yaml`, `base/worker.yaml`):

| Process  | Startup                                                         | Liveness                                       | Readiness                              |
| -------- | --------------------------------------------------------------- | ---------------------------------------------- | -------------------------------------- |
| api      | `GET /healthz` on `http`, every 2 s, 30 failures allowed (60 s) | `GET /healthz`, every 20 s, default 3 failures | `GET /readyz`, every 5 s, 2 failures   |
| worker   | `GET /readyz` on `metrics`, every 5 s, 24 failures allowed (120 s) | `GET /healthz` on `metrics`, every 20 s        | `GET /readyz` on `metrics`, every 10 s |
| postgres | none                                                            | `pg_isready`, every 20 s, 6 failures           | `pg_isready`, every 5 s                |

The api readiness only gates the Service. The worker has no Service, so its readiness is informational (rollout progress only).

## 5. Graceful shutdown

**Verified** (`cmd/gitorgasm/main.go`):

1. `signal.NotifyContext` cancels the root context on SIGTERM or SIGINT.
2. `serve` calls `http.Server.Shutdown` on every server. New connections stop. In-flight requests finish.
3. The worker calls `river.Client.Stop`. It stops fetching jobs and waits for running jobs. Jobs not finished in time are retried later (comment in `runWorker`).
4. The tracer provider flushes spans.
5. Steps 2 and 3 share one deadline `SHUTDOWN_TIMEOUT` (default `25s`, `internal/config/config.go`). The api flushes traces in its own 5 s after that deadline.

**Verified** (manifests): `terminationGracePeriodSeconds` is 40 on `api` and 40 on `worker`. Both exceed `SHUTDOWN_TIMEOUT=25s` (ConfigMap `gitorgasm-core`). The api budget is the 5 s `preStop` drain, then `SHUTDOWN_TIMEOUT`, then its own 5 s trace flush, plus 5 s margin; `core/internal/deploycheck` checks this sum. The worker gets more time because running jobs may need the full 25 s plus River shutdown.

## 6. Dashboards and alerts (Planned, Stage 1.5 / 6)

Grafana dashboard `Gitorgasm` (provision through the cluster repository like other dashboards):

- API request rate and error ratio by route.
- API p50 / p95 / p99 latency by route.
- GitHub requests by operation and status, and rate-limit remaining.
- Pod memory against limit (`container_memory_working_set_bytes`, from cAdvisor), and `go_memstats_heap_inuse_bytes`.
- Loki panel: `{namespace="gitorgasm"} | json | level="ERROR"`.

Alert rules (PromQL examples; thresholds are starting points, not measurements):

```promql
# API 5xx ratio above 5% for 10 minutes
sum(rate(gitorgasm_http_requests_total{status=~"5.."}[5m]))
  / sum(rate(gitorgasm_http_requests_total[5m])) > 0.05

# API p95 latency above 1 s for 10 minutes (excluding webhooks and health)
histogram_quantile(0.95, sum by (le) (rate(gitorgasm_http_request_duration_seconds_bucket{route!~".*(healthz|readyz).*"}[5m]))) > 1

# GitHub rate-limit budget low
min(gitorgasm_github_rate_limit_remaining) < 500

# GitHub errors (5xx or transport) dominate
sum(rate(gitorgasm_github_requests_total{status=~"5xx|error"}[10m]))
  / sum(rate(gitorgasm_github_requests_total[10m])) > 0.2

# Fewer than two scraped Gitorgasm processes (api + worker) are up
(count(up{namespace="gitorgasm"} == 1) or vector(0)) < 2

# Memory near the limit (limits are 384Mi on api and 320Mi on worker; GOMEMLIMIT is a 64MiB soft target on both)
max(container_memory_working_set_bytes{namespace="gitorgasm", container=~"api|worker"}) > 230 * 1024 * 1024
```

**Assumption**: the `namespace` label exists on scraped series. It depends on relabel rules in `k8s/monitoring/prometheus-configmap.yaml`. Pods carry `app.kubernetes.io/name` (`api`, `worker`), not `app`. Check which pod labels the relabel rules copy before you create per-process alerts.

### Job and backlog alerts

These rules belong in the cluster repository's existing Grafana alert group and notification route, with one-minute evaluation; this repository keeps no rule files. The selectors use the namespace `gitorgasm` (**Verified** `deploy/kustomize/base/kustomization.yaml`) and the container `worker` (**Verified** `deploy/kustomize/base/worker.yaml`), which the pod-annotation scrape copies into the `namespace` and `container` labels (**Assumption**, see above). Every rule has a pending duration (`for`).

| Rule | Expression | For | Severity |
| ---- | ---------- | --- | -------- |
| Incremental attempts repeatedly fail | `sum(increase(gitorgasm_jobs_total{namespace="gitorgasm",container="worker",kind="ingest_incremental",outcome=~"retryable\|discarded"}[30m])) >= 3` | 5m | warning |
| Unresolved incremental work | `(max(gitorgasm_contribution_dirty_oldest_age_seconds{namespace="gitorgasm",container="worker",state=~"pending\|backoff"}) > 21600) or (sum(gitorgasm_contribution_dirty_sources{namespace="gitorgasm",container="worker",state="quarantined"}) > 0)` | 15m | page |
| Queue metrics are blind | `(time() - max(gitorgasm_job_metrics_last_success_timestamp_seconds{namespace="gitorgasm",container="worker"}) > 300) or absent(gitorgasm_job_metrics_last_success_timestamp_seconds{namespace="gitorgasm",container="worker"})` | 5m | warning, same route |
| A job used all its attempts | `sum by (kind) (increase(gitorgasm_jobs_total{namespace="gitorgasm",container="worker",outcome="discarded"}[1h])) > 0` | 5m | warning |
| Collection run idle | `max(gitorgasm_ingestion_idle_runs{namespace="gitorgasm",container="worker"}) > 0` | 15m | warning |

`\|` escapes the table separator: the regular expressions are `retryable|discarded` and `pending|backoff`.

- The first rule catches repeated executor failures early. It is not the only page: rescuer discards are not worker events.
- The second rule is the page. A source that stays unresolved pages after about 6 hours 15 minutes, even when no job is runnable. A quarantine pages after 15 minutes even if all other work drains.
- The third rule keeps an unavailable sampler from turning the second rule silently green. `/metrics` still answers while a query fails, with the last values.
- The last two rules add detail. An idle full collection run has no dirty source, so the second rule does not see it.
- `gitorgasm_ingestions_stalled` counts running attempts without checkpoint progress for fifteen minutes; no rule here alerts on it, and the worker logs a warning at most every 30 minutes while it is above zero.

For a stalled contribution backlog, compare `gitorgasm_contribution_dirty_sources` by state with `gitorgasm_contribution_dirty_quarantined_sources`. Do not acknowledge or delete dirty sources to clear the age. For a stalled queue, check `gitorgasm_job_oldest_due_age_seconds` and the `retryable`, `discarded`, and `interrupted` outcomes in `gitorgasm_jobs_total`. A growing age with few completions warrants inspection of worker health and upstream errors. Do not reset the queue to clear the metric. For metadata freshness, use `gitorgasm_installation_sync_oldest_age_seconds` and the configured reconcile interval.
