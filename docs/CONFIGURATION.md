# Configuration

InfraGate uses two main configuration styles:

- `config/.env` for Docker Compose and local/runtime deployment
- Helm `values.yaml` and override files for Kubernetes deployment

Preferred database configuration:

- `DATABASE_URL` for Supabase or any managed PostgreSQL instance
- `DB_*` only when you want split host/user/password values
- `POSTGRES_*` should be treated as legacy compatibility variables, not the primary path

## Local Configuration

`config/.env` is the only local/runtime source. Backend, Next.js, and Docker Compose all read it. Compose only overrides Redis (`redis:6379`) and the in-container CA path.

Keep `APP_ENV` aligned with the database you point at: `local` only for local Postgres; `production` when using Supabase/Railway/RDS. The backend refuses to start on a managed/prod DB host with a non-prod `APP_ENV`. On Railway, set service variable `APP_ENV=production` (the production image also defaults to it and no longer bakes `config/.env`).

Start with:

```bash
cp config/.env.example config/.env
make env-sync
make compose-dev
```

Or:

```bash
docker compose --env-file config/.env --profile dev up -d --build
```

`make frontend-dev`, `make admin-dev`, `make devops-dev`, and `make backend-run` also load `config/.env`. Do not set portal URLs or `NEXT_PUBLIC_API_URL` in docker-compose.

## Key Runtime Settings

### Backend core settings

| Variable | Purpose |
| --- | --- |
| `DATABASE_URL` | Preferred full database DSN override for Supabase or managed Postgres |
| `DB_HOST`, `DB_PORT`, `DB_USER`, `DB_PASSWORD`, `DB_NAME` | Optional split PostgreSQL connection settings |
| `DB_SSLROOTCERT` | Optional CA certificate path for managed Postgres TLS verification |
| `REDIS_ADDR`, `REDIS_PASSWORD`, `REDIS_DB` | Redis cache and queue connection |
| `GITHUB_OWNER`, `GITHUB_REPO`, `GITHUB_TOKEN` | GitHub integration for PR workflows |
| `GITLAB_TOKEN` | GitLab, for builds and checks. The scope `read_api` is enough to read. Starting a build needs `api` |
| A name that you choose, such as `AZURE_READ_KEY` | Read-only key of an Azure or Google Cloud account. The account stores only this name. See [HOW_TO_USE.md](./HOW_TO_USE.md#connect-an-azure-or-google-cloud-account) |
| `ADMIN_SECRET` | Secret for emergency admin access (`X-Admin-Secret`). This access is always off in production. Elsewhere all three values are needed |
| `ADMIN_BREAKGLASS_USER_ID` | Its own account for emergency access. Low numbers (under 1000) are refused |
| `ADMIN_BREAKGLASS_TOTP_SECRET` | Base32 secret of an authenticator app. Each call sends a fresh one-time code, and each code works once |
| `APP_ENV` | Runtime tier (`local`, `production` / `prod`, …). **Railway production must set `APP_ENV=production`.** The production image defaults to `production` and does not bake `config/.env`. Startup refuses managed/prod database hosts (Supabase, Railway, RDS, …) when `APP_ENV` is not production, and refuses `RAILWAY_ENVIRONMENT=production` with a non-prod `APP_ENV`. Exceptional break-glass: `ALLOW_NONPROD_APP_ENV_WITH_REMOTE_DB=true`. |
| `SESSION_SECRET` or `JWT_SECRET` | HMAC key for signed session tokens. Also encrypts saved webhook, Jira and cluster secrets, so **changing it means entering those again**. Required when `APP_ENV=production` |
| `API_KEY_HASH_SECRET` | API key hash pepper. Required when `APP_ENV=production` |
| `ALLOW_TEST_OTP` | Dev/CI only. If `true` outside production, API may include `otp_for_testing` when SMTP is down. **Leave unset/false for customer deployments** — portals never display test OTPs. |
| `SMTP_*` | Required for login 2FA and password reset. Without `SMTP_HOST`, enabling 2FA blocks login with a clear error. Maintenance, on-call cover, major-incident, and IAM grant messages are still saved in the app when SMTP is empty; they are emailed only when `SMTP_HOST` is set. See [FLOWS.md](./FLOWS.md#who-is-told). |
| `CORS_ALLOWED_ORIGINS` | Extra comma-separated browser origins. Portal URLs are already allowed. `*` is ignored. When `APP_ENV=production`, `http://localhost` / `127.0.0.1` origins are stripped even if listed. |
| `FRONTEND_URL`, `ADMIN_FRONTEND_URL`, `DEVOPS_FRONTEND_URL` | Portal URLs used for CORS, links, and emails. Point these at your **custom domain** (not the default `*.up.railway.app` hostname) so password-reset and SSO return links match the live portal. With one portal, set all three to the same custom host. |
| `IAM_ACCESS_GITHUB_OWNER`, `IAM_ACCESS_GITHUB_REPO`, `IAM_ACCESS_WORKFLOW` | Access-file repo for grant/revoke dispatches. Defaults: `shashank3656` / `project_infra` / `iam-access.yaml`. Copy [docs/workflows/iam-access.yaml](./workflows/iam-access.yaml) into that repo so `mode=revoke` is accepted and the workflow reports `removed` or `removal_failed`. Until it does, ended access shows "Removal not confirmed". |
| `IAM_ACCESS_CALLBACK_SECRET` | Shared secret for `POST /api/webhooks/iam-access` (also as GitHub Actions secret `OPSTRELLIS_IAM_CALLBACK_SECRET`). |
| `DEFAULT_ADMIN_USERNAME`, `DEFAULT_ADMIN_PASSWORD`, `DEFAULT_ADMIN_EMAIL` | Initial admin bootstrap |
| `SLACK_WEBHOOK_URL`, `TEAMS_WEBHOOK_URL`, `OPS_NOTIFICATION_WEBHOOK_URL` | Optional notification targets |
| `GITHUB_WEBHOOK_SECRET` | Checks GitHub events. Not set: every event is refused. |
| `CI_WEBHOOK_SECRET` | Checks pipeline calls to `POST /api/webhooks/ci`. Not set: refused. |
| `SLACK_SIGNING_SECRET`, `TEAMS_OUTGOING_SECRET`, `CHATOPS_SECRET` | Check chat commands from Slack, Teams or a relay. Not set: refused. |
| `CHATOPS_USERS` | Links chat people to portal people for commands that change something, for example `U012ABCDEF=alice`. |
| `WORKLOAD_ALLOWED_REPOSITORIES` | Repositories that may sign in from a pipeline, for example `github:acme/infra@main`. Not set: refused. |
| `EXTERNAL_STATUS_INGRESS_SECRET` | Optional. Lets AWS and Azure health events in without a webhook of the **Outside status** use. |
| `WEBHOOK_ALLOWED_INTERNAL_HOSTS` | Optional, comma-separated. Hosts inside your network that outgoing webhooks may call. All other internal addresses are refused. |
| `SSO_AUTH_SHARED_SECRET` | Needed only for `POST /api/auth/sso/login`. Not set: refused. |
| `OIDC_EMAIL_TRUSTED` | Optional. `true` lets company sign-in join an account when the provider does not say that the email is confirmed. Use it only with a provider you control. |
| `TRUSTED_PROXY` | Optional. See the note in `config/.env.example`. |
| `SMTP_*` | Email delivery settings |
| `OTEL_*` | OpenTelemetry tracing and metrics |
| `AWS_WORKLOAD_ROLE_ARN` | Optional IAM role assumed after GitHub/GitLab OIDC verify (repo as subject) |
| `GCP_WORKLOAD_SERVICE_ACCOUNT` | Optional GCP SA recorded after OIDC verify; no GCP key is minted |
| `COPILOT_API_KEY`, `OPENAI_API_KEY` | Optional model key for the assistant, including the Cost analysis assistant. |
| `RECORD_DOCS_S3_BUCKET` | S3 bucket for incident, change, and problem files. Postgres stores metadata only. Upload fails if unset. |
| `RECORD_DOCS_S3_PREFIX` | Optional key prefix. Default `Incidents`. |

### How long data is kept

Notices, GitHub logs, handled GitHub and Jira events, and finished outgoing messages are deleted after 90 days. The audit log is kept.

### Cost analysis assistant

The Cost analysis assistant and the grounded assistant share `POST /api/copilot` and these optional model settings. The same values are listed in `config/.env.example`.

| Variable | Purpose |
| --- | --- |
| `COPILOT_API_KEY` | API key for the model endpoint. |
| `OPENAI_API_KEY` | Used when `COPILOT_API_KEY` is unset. |
| `COPILOT_API_URL` | Chat completions endpoint. Default `https://api.openai.com/v1/chat/completions`. |
| `COPILOT_MODEL` | Model name. Default `gpt-4o-mini`. |

When both keys are unset, or the model request fails or exceeds 12 seconds, the assistant shows the matching records and says that no written answer is available. DevOps managers can turn written answers off and set an hourly limit on `/assistant-settings`. Cost requests are sanitized before they are sent to the model. `GET /api/cost/ai-proof` reports redaction counts for cost-related requests. The request flow is described in [AI_ASSISTANT.md](./AI_ASSISTANT.md).

The areas of the AI, whether each one may see code, and the monthly number of uses are set on `/assistant-settings`. `AI_PROVIDER` is the name shown there. `AI_PRICE_INPUT_USD` and `AI_PRICE_OUTPUT_USD` are the prices for a million tokens; without them the cost shows as unknown.

### Saved keys

| Variable | Purpose |
| --- | --- |
| `SECRET_MASTER_KEY` | Locks saved keys. At least 32 random characters, used for nothing else. Without it no new key can be saved. Keep a copy: without it the saved keys are lost. |
| `SECRET_MASTER_KEY_PREVIOUS` | Only for a key change. Put the old key here and the new one in `SECRET_MASTER_KEY`, start once, and then remove it. |

### GitHub App

The app lets people choose which repositories are read, and writes the pull request comment. Set all five values: `GITHUB_APP_ID`, `GITHUB_APP_SLUG`, `GITHUB_APP_PRIVATE_KEY`, `GITHUB_APP_CLIENT_ID`, `GITHUB_APP_CLIENT_SECRET`. How to make the app is in [HOW_TO_USE.md](./HOW_TO_USE.md#before-you-start-set-up-the-server-once). Events come in at `/api/webhooks/github`, signed with `GITHUB_WEBHOOK_SECRET`.

### Test site

`backend test-site reset` empties and fills a test database. It needs `APP_ENV=test` and `TEST_SITE_PASSWORD` (at least 14 characters), and refuses a database that it did not fill itself. A hosted test database also needs `ALLOW_NONPROD_APP_ENV_WITH_REMOTE_DB=true`. See [HOW_TO_USE.md](./HOW_TO_USE.md#a-separate-test-site).

Every answer of the API has the header `X-Server-Copy`, a random name that is new at each start. `devops-frontend/scripts/two-copies.mjs` uses it to check a test site with two copies.

### Restarts, logs and the real browser

All three are off without these values. Keys stay on the server: the pages hold only the name of the setting.

| Variable | Purpose |
| --- | --- |
| `RESTART_KEY_<NAME>` | Token of a cluster account that may only `get` and `patch` deployments. Limit it to some namespaces in the cluster itself. |
| `RESTART_KEY_<NAME>_CA` | Optional. The certificate of the cluster in PEM form, when it is not publicly trusted. |
| `LOG_KEY_<NAME>` | Read-only key of Loki or Tempo. Use `user:password` for a login, or only the token. |
| `CHECK_BROWSER_PATH` | Place of Chromium, `/usr/bin/chromium-browser` in the image built with `WITH_BROWSER=true`. This makes the image about 600 MB larger, and a test needs about 1 GB more memory. |
| `CHECK_BROWSER_NO_SANDBOX` | `true` only on a host where Chromium can't make its own sandbox. The browser is then less protected from the page it opens. |

### Kubernetes cluster connections (DevOps)

| Variable | Purpose |
| --- | --- |
| `K8S_SECRET_REF_<REF>` | Server-side secret for onboarding `secret_ref` mode. `<REF>` is the uppercase ref with `-` and `.` → `_` (e.g. ref `prod-eks` → `K8S_SECRET_REF_PROD_EKS`). |
| `K8S_SECRET_REFS` | Optional JSON map `{"ref-name":"credential material"}` when you prefer one env var for many refs. |
| `K8S_SKIP_ENDPOINT_PROBE` | If `true` / `1`, **Test connection** skips live HTTPS probe to the cluster `/version` (local dev only; keep false in production). |

Pasted kubeconfigs and tokens are encrypted at rest (`enc:v1:`) using the same key material as `SESSION_SECRET` / `JWT_SECRET`. List APIs never return credential bodies.

### Frontend core settings

All frontends rely on:

| Variable | Purpose |
| --- | --- |
| `NEXT_PUBLIC_API_URL` | Browser-visible backend API URL |

Important: `NEXT_PUBLIC_API_URL` is frequently build-time sensitive for the frontends. Keep the built image value and runtime value aligned.

## Secrets vs Non-Secrets

Use this split consistently:

### Non-secrets

- hostnames
- ports
- feature toggles
- timeouts
- public base URLs

### Secrets

- database passwords
- GitHub tokens
- webhook secrets
- admin secret
- SMTP passwords
- JWT / API key hashing secrets
- SSO shared secrets
- `K8S_SECRET_REF_*` values and entries in `K8S_SECRET_REFS`

## Helm Values

The Helm chart keeps configuration in:

- `backend.env`
- `backend.secretEnv`
- `frontends.user.env`
- `frontends.admin.env`
- `frontends.devops.env`
- matching `secretEnv` blocks when needed

For managed Postgres CA certificates in Helm:

- pass `DATABASE_URL` in `backend.secretEnv` when possible
- set `backend.env.DB_SSLROOTCERT` to the in-container cert path
- mount the certificate with `backend.extraVolumes` and `backend.extraVolumeMounts`

Recommended pattern:

1. keep shared defaults in `helm/infragate/values.yaml`
2. create an environment-specific override file
3. inject real secrets from CI/CD or secret management, not by editing the chart defaults directly

### Cloud Connectivity Investigator (CLOUD-NET-01)

| Variable | Purpose |
| --- | --- |
| `CONNECTIVITY_LOCAL_PROBE` | When `true`, may run API-host DNS/TCP/TLS **only if a healthy agent is selected**. Offline agents always finalise Inconclusive. Default: enabled outside production. |
| `CONNECTIVITY_ALLOW_EXTERNAL` | When `true`, allow non-allowlisted public destinations. Default: closed. |
| `CONNECTIVITY_ALLOW_UNLISTED_EXTERNAL` | Non-prod escape hatch for unlisted public hosts when explicitly `true`. |
| `CONNECTIVITY_AWS_ENABLED` | Enable AWS Reachability Analyzer static adapter. |
| `CONNECTIVITY_AZURE_ENABLED` | Enable Azure Connection Troubleshoot after capability tests. |
| `CONNECTIVITY_GCP_ENABLED` | Enable GCP Connectivity Tests after capability tests. |
| `CONNECTIVITY_WORKER_INTERVAL_SEC` | Queue poll interval (default `5`). |
| `CONNECTIVITY_RATE_WINDOW_SEC` | Per-destination rate window (default `60`). |
| `CONNECTIVITY_RATE_MAX` | Max runs per destination per window (default `5`). |
| `CONNECTIVITY_RETAIN_DAYS` | Metadata retention for completed runs (default `90`). |
| `CONNECTIVITY_DISABLE_NEW_RUNS` | Rollback kill-switch: when `true`, blocks new runs; does not alter networks or delete evidence. |
| `ALLOW_CONNECTIVITY_FIXTURES` | Seed fixtures; hard-disabled when `APP_ENV` is production. |

### Resource Cleanup Lifecycle (CLOUD-RCL-01)

| Variable | Purpose |
| --- | --- |
| `CLEANUP_PILOT_PROVIDER` | Pilot cloud for discovery heuristics (default `aws`). |
| `CLEANUP_INACTIVITY_DAYS` | Evidence window for unattached/unassociated rules (default `14`). |
| `CLEANUP_WORKER_INTERVAL_SEC` | Background pass interval (default `21600` = 6h). |
| `CLEANUP_DISABLE_DISCOVERY` | When `true`, skips discovery scans/worker. |
| `CLEANUP_EXECUTION_ENABLED` | Phase 3. When unset/false, `/plans/{id}/execute` stays disabled. |
| `CLEANUP_EXECUTION_MODE` | `simulate` (default) or `live`. Simulate records `simulation_completed` only — no inventory retire, no verified savings, no cloud deletes. |
| `CLEANUP_LIVE_DELETE` | Second kill-switch. Required with mode=`live` for EC2 DeleteVolume / ReleaseAddress. |
| `CLEANUP_REQUIRE_SEPARATE_APPROVER` | Default `true`. Owner cannot approve their own retirement plan. |
| `CLEANUP_AUTO_SCHEDULE_ENABLED` | When `true`, worker runs enabled `/api/cleanup/schedules` ~daily. |
| `ALLOW_CLEANUP_FIXTURES` | Non-prod seed fixtures; blocked in production unless explicitly allowed. |

## Recommended Production Practice

- prefer `DATABASE_URL` when using Supabase
- point `DB_SSLROOTCERT` to your CA file when your provider requires certificate validation
- do not run a separate local Postgres service unless you explicitly want one
- never rely on the fallback values inside `docker-compose.yml`
- never commit real secrets to git
- keep API URLs browser-reachable
- store Helm override files outside the repo or in a separate secret-managed location if they contain real values
