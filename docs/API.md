# OpsTrellis — API reference

Every HTTP route registered by the Go backend (`backend/main.go`) is listed here. Feature behaviour is in [FEATURES.md](./FEATURES.md).

Base URL: `NEXT_PUBLIC_API_URL` (local default `http://localhost:8080`).

Live stubs: `GET /swagger.json`, `GET /api-docs` (the in-process spec is incomplete; this file is the source of truth).

---

## Conventions

### Auth

| Audience | How |
| --- | --- |
| Portal (browser) | `Authorization: Bearer <token>` from `POST /api/auth/login` (email or username). Browser key: `devops_token`. Tokens are HMAC-signed HS256 JWTs. Legacy `userID:unix` values return 401. Section grants decide what each person sees. |
| Admin capabilities | Same portal token with `role=admin`, **or** `X-Admin-Secret: $ADMIN_SECRET` with a one-time code for emergency access. That is off in production. See [CONFIGURATION.md](./CONFIGURATION.md). |
| DevOps operator | Portal token for `user_type=devops_user` **or** `role=admin`. |
| DevOps manager | Same as DevOps, plus `devops_profiles.is_manager = true`. Many write routes require this. |
| Inbound webhooks | `X-CI-Secret` / `X-OpsTrellis-Secret` / `X-Webhook-Secret` matching `CHANGE_WEBHOOK_SECRET`, `ALERT_WEBHOOK_SECRET`, `CI_WEBHOOK_SECRET`, or an Admin inbound source. **Or** `X-Hub-Signature-256: sha256=<hex>` HMAC of the raw body. Unsigned posts return **401**. |

There is one portal app. People are added through Portal Access; there is no public sign-up screen.

### Errors

JSON: `{ "error": "<message>", "status": "error" }`. Common codes: `400` bad input, `401` missing/invalid token, `403` wrong role, `404` not found, `409` conflict, `428` promotion/intel gate needs acknowledgement, `503` database down.

`OPTIONS` is allowed on all routes (CORS).

### Limits

A request body over 1 MB is refused with **413**. Files, scan results and some webhooks may be larger. A body must arrive within 2 minutes.

### Query filters used in many list routes

`project_id`, `environment`, `status`, `q` (search), `change_type`, `team`, `cloud`.

---

## Public / probes

| Method | Path | Auth | What it does |
| --- | --- | --- | --- |
| GET | `/health` | none | Liveness. `{ status, time, database, cache, github, pending_approval_count, dependencies }`. |
| GET | `/ready` | none | Readiness. **503** if Postgres (or enabled Redis) is down. |
| GET | `/swagger.json` | none | Partial OpenAPI 3 stub. |
| GET | `/api-docs` | none | Swagger UI wrapper. |

---

## Auth and account

| Method | Path | Auth | Body / query | What it does |
| --- | --- | --- | --- | --- |
| POST | `/api/auth/signup` | none | — | Closed: always **403**. Accounts are created by an administrator under Portal Access. |
| POST | `/api/auth/login` | none | `{ username, password, portal? }` | `username` accepts email or username. Returns `{ token, user }`. If email 2FA is enabled (`totp_enabled`), returns `{ requires_otp, pending_2fa_token, email_hint }` and sends the OTP via **SMTP** (synchronous). Blocked when portal SSO is required (except admin). |
| POST | `/api/auth/resend-2fa` | none | `{ pending_2fa_token }` | Issues a new OTP email for an in-progress login challenge. Returns a new `pending_2fa_token`. |
| GET | `/api/public/sso/options` | none | `?portal=user\|devops` | `{ enabled, mode, provider, login_url }`. OIDC login_url defaults to `/api/auth/oidc/start`. |
| GET | `/api/auth/oidc/start` | none | `?portal=` | Redirects to the IdP. |
| GET | `/api/auth/oidc/callback` | none | `code`, `state` | Needs the cookie set by `/start`. Redirects to the portal `/login?sso_code=` (one use, 1 minute) or `?sso_error=`. |
| POST | `/api/auth/oidc/exchange` | none | `{ code, verifier }` | Swaps the code for a session. Only the page that started the sign-in has the verifier. |
| POST | `/api/auth/sso/login` | `X-SSO-Auth-Secret` (refused when `SSO_AUTH_SHARED_SECRET` is not set) | directory user JSON | Existing JIT/SSO session mint (IdP adapters). |
| POST | `/api/auth/workload/github` | GitHub OIDC JWT | Bearer token or `{ token }` | Verifies Actions OIDC (`aud` default `opstrellis`; `setuops` is still accepted). Then assumes `AWS_WORKLOAD_ROLE_ARN` with `repo:` subject. Response `exchange` may include short-lived creds; they are not persisted. The repository must be in `WORKLOAD_ALLOWED_REPOSITORIES` (403 otherwise). |
| POST | `/api/auth/workload/gitlab` | GitLab OIDC JWT | Bearer token or `{ token }` | Verifies GitLab CI OIDC (`aud` default `opstrellis`; `setuops` is still accepted). Same cloud-role exchange using `project:` subject. The repository must be in `WORKLOAD_ALLOWED_REPOSITORIES` (403 otherwise). |
| POST | `/api/auth/forgot-password` | none | `{ email }` (email or username) | Sends a reset link valid for one hour. Always answers 200 with the same message, whether or not the account exists. |
| POST | `/api/auth/reset-password` | none | `{ token, password }` | Sets a new password. |
| POST | `/api/auth/verify-2fa` | pending | `{ code }` or `{ token, code }` | Completes 2FA login. |
| GET | `/api/verify-email` | none | `?token=` | Marks email verified. |
| POST | `/api/verify-otp` | none | `{ email, otp }` | Verifies signup OTP. |
| POST | `/api/resend-verification` | user | — | Resends OTP / link. |
| GET | `/api/me` | user | — | Current user + role + user_type. |
| GET | `/api/me/workspace` | user | — | Attention Home: `needs_you`, `failed`, `pipeline`, `activity`. |
| POST | `/api/change-password` | user | `{ current_password, new_password }` | Change password. |
| GET | `/api/me/2fa` | user | — | 2FA status. |
| POST | `/api/me/2fa` | user | enable payload | Enable 2FA. |
| DELETE | `/api/me/2fa` | user | `{ password }` | Disable 2FA. Like enabling, it signs out the other sessions, sends a notice and returns a new `token`. |
| GET | `/api/me/api-keys` | session only | — | List automation keys. |
| POST | `/api/me/api-keys` | session only | `{ name, scopes }` | Create a key (secret shown once). |
| DELETE | `/api/me/api-keys/:id` | session only | — | Revoke a key. |
| GET | `/api/me/notification-preferences` | user | — | Email/Slack prefs. |
| PATCH | `/api/me/notification-preferences` | user | prefs object | Update prefs. |
| GET | `/api/me/notifications` | user | `?since=` | Inbox. `since` returns `updated_count` for the badge. |
| POST | `/api/me/notifications` | user | `{ ids }` or mark-all | Mark read. |

`PATCH /api/users/:id/role` and `PATCH /api/users/:id/verify` accept `X-Admin-Secret` (bootstrap). Prefer `/api/admin/users/:id`.

---

## User — requests, history, helpers

| Method | Path | Auth | Body / query | What it does |
| --- | --- | --- | --- | --- |
| POST | `/api/request` | user | `{ team, env, cloud, service, project_id, config, template_id, … }` | Create an infra request. Status is pending manager or pending DevOps. |
| GET | `/api/request/:id` | user | — | Request detail (must be visible to the user). |
| POST | `/create-pr` | verified contributor / admin | same shape as request | Skip the queue and open a GitOps PR immediately. Rare; most users use `/api/request`. |
| GET | `/api/history` | user | `?project_id=&environment=`/`env=` `&team=&status=` | The user's requests; a manager also sees teammates, admin and DevOps see all. `user_id=` works only for people the caller may see (403 otherwise). An API key needs `history:read`. ScopeBar sends project and environment. |
| GET | `/api/history/:id` | user | — | Single history row + `delivery` (pipeline/SHA/promote snapshot, BRD-08). |
| GET | `/api/stats` | user | — | Home counters. An API key needs `history:read`. |
| GET | `/api/search` | user | `?q=` | Search requests / projects / templates. |
| GET | `/api/golden-paths` | user | — | Suggested request paths. |
| GET | `/api/cost-guardrail` | user | query | Whether the filled form exceeds policy. |
| POST | `/api/cost-estimate` | user | request-shaped body | Estimated monthly cost. |
| POST | `/api/copilot` | signed-in | `{ query, record?: {kind,id}, history?: [{question, records}], path, title, portal, context }` | `statements[]` with citations, `unknowns[]`, `mode`, `notice`, `answer_id`. Access to every record is checked again for each question. Refuses to act. See [AI_ASSISTANT.md](./AI_ASSISTANT.md#response). |
| POST | `/api/copilot/brief` | signed-in, record access | `{ record: {kind: incident\|request\|review\|handover\|overview, id}, version? }` | `sections[]` of cited statements, `question` (requests), `written`, `notice`, `updated_at`, `version`, `plan_hash`, `answer_id`. `{ unchanged: true }` when `version` is still current. 404 when the caller cannot open the record. |
| POST | `/api/copilot/feedback` | signed-in, own answer | `{ answer_id, rating: useful\|not_right, reason? }` | 404 for someone else's answer. |
| GET | `/api/templates` | user | — | Published templates. |
| GET | `/api/templates/:id` | user | — | Template detail / schema. |
| GET | `/api/me/saved-configs` | user | — | Saved form drafts. |
| POST | `/api/me/saved-configs` | user | config object | Save a draft. |
| GET/PATCH/DELETE | `/api/me/saved-configs/:id` | user | — | One draft. |
| GET | `/api/me/pending-manager-approval` | user | — | Count of requests waiting on this user as team lead. |

---

## User — projects, teams, changes, incidents

| Method | Path | Auth | Query | What it does |
| --- | --- | --- | --- | --- |
| GET | `/api/me/projects` | user | — | Visible projects. |
| GET | `/api/me/projects/:id` | user | — | One project. |
| GET | `/api/me/teams` | user | — | Teams. **403** if the user is in none (onboarding signal). |
| GET | `/api/me/managed-teams` | user | — | Teams this user can manage. |
| GET | `/api/me/teams/:id/members` | manager | — | Members. |
| POST | `/api/me/teams/:id/members` | manager | `{ user_id }` | Add member. |
| GET | `/api/me/changes` | user | `project_id`, `environment`, `status`, `q`, `change_type` | CHGs on visible projects only. Unmapped CHGs omitted. |
| GET | `/api/me/changes/:id` | user | — | One CHG if visible. Includes `delivery`, cost delta, policy status, `blast_radius`, and live-vs-CHG `drift`. |
| GET | `/api/me/scorecards` | user | `environment` | Scorecards for services on visible projects, including live-vs-CHG drift. |
| GET | `/api/me/incidents` | user | `project_id`, `environment`, `status` | Assigned to the user **or** on a visible project. |
| GET | `/api/me/incidents/:id` | user | — | One INC if visible. Includes generated `review` and saved `postmortem` (read). |

---

## Admin — people and teams

| Method | Path | Auth | Body / query | What it does |
| --- | --- | --- | --- | --- |
| GET | `/api/admin/workspace` | admin | — | Attention Home: `needs_you`, `failed`, `pipeline`, `activity`. |
| GET | `/api/admin/users` | admin | — | Directory (portal + devops metadata). |
| POST | `/api/admin/users` | admin | `{ username, email, password, user_type, … }` | Create a portal or DevOps user. |
| GET | `/api/admin/users/:id` | admin | — | Profile. |
| PATCH | `/api/admin/users/:id` | admin | profile fields | Update. |
| DELETE | `/api/admin/users/:id` | admin | — | Delete. |
| GET | `/api/admin/devops-users` | admin | — | Dropdown for ticket reassignment. |
| GET | `/api/admin/teams` | admin | — | All teams. |
| POST | `/api/admin/teams` | admin | `{ name, default_env, default_cloud }` | Create team. |
| GET | `/api/admin/teams/:id` | admin | — | Team + members. |
| PATCH | `/api/admin/teams/:id` | admin | `{ default_env, default_cloud }` | Update defaults. |
| DELETE | `/api/admin/teams/:id` | admin | — | Delete team. |
| POST | `/api/admin/teams/:id/members` | admin | `{ user_id, role }` | Add member. |
| PATCH | `/api/admin/teams/:id/members/:user_id` | admin | `{ role }` | Change member role. |
| DELETE | `/api/admin/teams/:id/members/:user_id` | admin | — | Remove member. |
| GET | `/api/admin/access-review` | admin | — | Access review directory. |
| GET | `/api/admin/team-ownership` | admin | — | Team ↔ project map. |
| GET | `/api/admin/user-activity` | admin | — | Login / action trail. |
| GET | `/api/admin/audit-log` | admin | — | Admin audit entries. |

---

## Admin — requests, analytics, projects, templates

| Method | Path | Auth | Body / query | What it does |
| --- | --- | --- | --- | --- |
| GET | `/api/admin/requests` | admin | filters | All infra requests. |
| GET | `/api/admin/requests/:id` | admin | — | Detail (secrets masked). |
| POST | `/api/admin/requests/:id/approve` | admin | optional note | Approve; may open GitOps PR. |
| POST | `/api/admin/requests/:id/reject` | admin | `{ reason }` | Reject. |
| PATCH | `/api/admin/requests/:id/status` | admin | `{ status }` | `in_progress` / `completed` / `rejected`. |
| POST | `/api/admin/requests/:id/reassign` | admin | `{ devops_user_id }` | Reassign. |
| POST | `/api/admin/requests/bulk-approve` | admin | `{ ids: number[] }` | Bulk approve. |
| POST | `/api/admin/requests/bulk-reject` | admin | `{ ids, reason }` | Bulk reject. |
| POST | `/api/admin/requests/bulk-status` | admin | `{ ids, status }` | Bulk status. |
| GET | `/api/admin/stats` | admin | — | Global request stats. |
| GET | `/api/admin/dashboard-stats` | admin | — | Dashboard tiles. |
| GET | `/api/admin/analytics/requests` | admin | — | Trend, by team/env/cloud, SLA. |
| GET | `/api/admin/sla-breach-check` | admin | — | Find at-risk tickets, notify, mark notified. |
| GET | `/api/admin/notifications` | admin | — | Admin inbox. |
| GET | `/api/admin/projects` | admin | — | Project catalog. |
| POST | `/api/admin/projects` | admin | project fields | Create. |
| GET | `/api/admin/projects/:id` | admin | — | Detail. |
| PATCH | `/api/admin/projects/:id` | admin | fields | Update. |
| GET | `/api/admin/project-analytics` | admin | — | Per-project volume. |
| GET | `/api/admin/templates` | admin | — | List. |
| POST | `/api/admin/templates` | admin | template | Create. |
| GET | `/api/admin/templates/:id` | admin | — | Detail. |
| PUT | `/api/admin/templates/:id` | admin | template | Replace. |
| DELETE | `/api/admin/templates/:id` | admin | — | Delete. |
| GET | `/api/admin/request-bundle-normalization` | admin | — | Preview legacy bundle rewrite. |
| POST | `/api/admin/request-bundle-normalization` | admin | — | Apply rewrite. |
| GET/POST | `/api/admin/saved-views` | admin | view object | Persist list filters. |
| GET/PATCH/DELETE | `/api/admin/saved-views/:id` | admin | — | One saved view. |

---

## Admin — integrations and read catalogs

| Method | Path | Auth | Body / query | What it does |
| --- | --- | --- | --- | --- |
| GET | `/api/admin/webhooks` | admin | — | Outgoing webhooks (`has_secret`, never the secret) and `events`, the list of events to choose from. |
| POST | `/api/admin/webhooks` | admin | `{ url, events, secret }` | Add one. `events` is a comma-separated list; an unknown event or an address inside the network is refused with **400**. |
| PATCH | `/api/admin/webhooks/:id` | admin | `{ url, events, secret, enabled }` | Update. An empty secret keeps the saved one. |
| DELETE | `/api/admin/webhooks/:id` | admin | — | Delete. |
| POST | `/api/admin/webhooks/:id/test` | admin | — | Send a test event now. Answers `{ delivered, message }`. |
| all | `/api/devops/outbound-webhooks`, `/:id`, `/:id/test` | manager | as above | The same calls for DevOps managers. Used by **Webhooks, Outgoing webhooks**. |
| GET/PUT | `/api/admin/sso/settings` | admin | provider, portal modes, JIT, claim flags | Enable OIDC / directory SSO. |
| POST | `/api/admin/sso/sync` | admin | — | Run directory sync now. |
| GET | `/api/admin/sso/audit` | admin | — | SSO audit entries. |
| GET | `/api/admin/inbound-sources` | admin | — | Extra inbound secrets (kinds: `change`, `alert`, `grafana`, …). |
| POST | `/api/admin/inbound-sources` | admin | `{ kind, name, secret }` or `{ kind, name, generate: true }` | Add a source. Create response includes `secret` and `reveal_seconds` (300) once. GET lists return `has_secret` only. |
| PATCH/DELETE | `/api/admin/inbound-sources/:id` | admin | — | Disable or remove. |
| GET | `/api/admin/changes` | admin | same filters as DevOps list | Full CHG catalog (read). |
| GET | `/api/admin/changes/:id` | admin | — | One CHG (read). Includes cost delta, policy status, `blast_radius`, and live-vs-CHG `drift`. |
| GET | `/api/admin/scorecards` | admin | `project_id`, `environment` | Read-only service scorecards, including live-vs-CHG drift. |
| GET | `/api/admin/evidence` | admin | `project_id`, `from`, `to`, `format=md` | 30-day evidence pack (JSON or Markdown). |
| GET | `/api/admin/incidents` | admin | `status`, `closed` | Full INC catalog (read). `closed=N` returns every open incident, the newest N closed ones and `closed_total`. |
| GET | `/api/admin/incidents/:id` | admin | — | One INC (read). Includes generated `review` and saved `postmortem`. |
| GET | `/api/admin/deploy-intelligence/feed` | admin | — | Read-only intel stream. |

---

## DevOps — session, workspace, people

| Method | Path | Auth | Query / body | What it does |
| --- | --- | --- | --- | --- |
| GET | `/api/devops/me` | devops | — | User + devops profile (`is_manager`). |
| GET | `/api/devops/workspace` | devops | `project_id`, `environment` | Overview for visible projects: `needs_you`, `failed`, `pipeline`, `activity`. Each item has a `reason`, a `rank` (1 is highest) and a `due_at` when it has a deadline. `unavailable` names sources that failed to load. 404 for a project the caller cannot see. |
| GET | `/api/devops/my-teams` | devops | — | Teams this DevOps user belongs to. |
| POST | `/api/devops/teams/:id/members` | manager | `{ user_id }` | Add a DevOps teammate. |
| GET | `/api/devops/users` | manager | — | DevOps users (workload filter). |
| GET | `/api/devops/users?audience=portal` | manager | — | **All portal users** for CHG Assigned-to. |
| GET | `/api/devops/dashboard-stats` | manager | — | Overview tiles. |
| GET | `/api/devops/notifications` | manager | — | Inbox. |
| GET | `/api/devops/workload` | manager | — | Open / in-progress / completed-this-week by team and person. |
| GET/POST | `/api/devops/saved-views` | devops | view | Persist filters. |
| GET/PATCH/DELETE | `/api/devops/saved-views/:id` | devops | — | One view. |

---

## DevOps — infra requests and approvals

| Method | Path | Auth | Query / body | What it does |
| --- | --- | --- | --- | --- |
| GET | `/api/devops/tickets` | devops | — | Tickets assigned to **me**. |
| GET | `/api/devops/requests` | manager | `id`, `team`, `project_id`, `env`/`environment`, `cloud`, `status`, `requester`, `sort`, `at_risk` | Full queue. ScopeBar sends project and environment. |
| GET | `/api/devops/requests/:id` | manager | — | Inspector payload includes `delivery` (CI/plan/promote snapshot) and `evidence` (risk and six cards). |
| POST | `/api/devops/requests/:id/approve` | manager | optional note | Approve and open GitOps PR. |
| POST | `/api/devops/requests/:id/reject` | manager | `{ reason }` | Reject. |
| POST | `/api/devops/requests/bulk-approve` | manager | `{ ids }` | Bulk approve. |
| POST | `/api/devops/requests/bulk-reject` | manager | `{ ids, reason }` | Bulk reject. |
| GET | `/api/devops/pending-approvals` | manager | — | `pending_devops_approval` only, limited to projects the caller can see. Config secrets are masked. |
| GET | `/api/devops/approval-queue` | manager | `project_id`, `environment` | Waiting requests in visible projects with a rule-based `risk` (`level`, `reasons`, `missing`), highest risk first, then earliest due date. Up to 100. |
| GET | `/api/devops/deployment-gate-approvals` | devops | — | Gate history, including high-risk merge acks. |
| GET | `/api/devops/approval-sla` | devops | — | Time-in-queue. |
| GET | `/api/devops/approval-notification-analytics` | devops | — | Who was notified, who responded. |
| GET | `/api/devops/pr-impact` | devops | repo/PR query | Diff / blast radius for a GitOps PR. |
| GET | `/api/devops/prs/:number/...` | devops | — | Impact for a numbered PR. |
| GET | `/api/devops/project-options` | devops | — | Project picker. |
| GET | `/api/devops/project-analytics` | devops | — | Volume by project. |

---

## DevOps — Change Requests

`change_requests` is unique on `(repo, sha, environment)`. Empty environment is stored as `unspecified`.

**Record shape (response `change`):** `id`, `change_number` (`CHG0000123`), `project_id`, `project_name`, `project_code`, `service`, `environment`, `repo`, `pr_number`, `pr_url`, `sha`, `previous_sha`, `title`, `author`, `summary`, `files[]`, `pipeline_url`, `change_type`, `status`, `watch_minutes`, `watch_started_at`, `watch_until`, `request_id`, `linked_incidents`, `baseline`, `latest_metrics`, `watch_remaining_minutes`, `rollback_hint`, `cab_status`, `cab_window_start`, `cab_window_end`, `linked_incident_id`, `assignee_user_id`, `assignee_username`, `priority`, `risk_level`, `impact`, `backout_plan`, `created_at`, `updated_at`.

| Method | Path | Auth | Query / body | What it does |
| --- | --- | --- | --- | --- |
| GET | `/api/devops/changes` | manager | `project_id`, `environment`, `status`, `q`, `change_type` | Catalog. |
| GET | `/api/devops/changes?mode=preview` | manager | — | Next `change_number` for the form. |
| POST | `/api/devops/changes` | manager | see body below | Manual create. Title required. Environment not required. |
| GET | `/api/devops/changes/:id` | manager | — | `{ change, change_brief, linked_incidents, blast_radius, drift, delivery }`. |
| GET/POST | `/api/devops/changes/:id/documents` | devops | multipart `file` | List or upload a file to the Incidents S3 bucket. |
| GET/DELETE | `/api/devops/changes/:id/documents/:docId` | devops | — | Download or remove. |
| PATCH | `/api/devops/changes/:id` | manager | `{ status }` | Move status (`resolved`, `closed`, `failed`, `cancelled`, `implementing` / `reopen`). Blocked if linked incidents are still open. |
| POST | `/api/devops/changes/:id/resolve` | manager | — | Watch/deploy succeeded. |
| POST | `/api/devops/changes/:id/close` | manager | — | Formal close. Prefer after resolved. |
| POST | `/api/devops/changes/:id/fail` | manager | — | Deploy failed. |
| POST | `/api/devops/changes/:id/cancel` | manager | — | Never shipped. |
| POST | `/api/devops/changes/:id/reopen` | manager | — | Back to `implementing`. |
| POST | `/api/devops/changes/:id/cab-approve` | devops user (authorizer) | — | Approve; moves `new` → `scheduled` when CAB pending. |
| POST | `/api/devops/changes/:id/schedule` | manager | — | `new` → `scheduled` (after approval or when CAB not required). |
| POST | `/api/devops/changes/:id/implement` | manager | — | `scheduled` → `implementing`. |
| POST | `/api/admin/changes/:id/cab-approve` | admin | — | Same approve as DevOps. |
| POST | `/api/devops/changes/:id/rollback` | manager | — | Record emergency CHG to `previous_sha`. Does not apply. Freeze/CAB still apply. |
| GET | `/api/devops/change-calendar` | devops | — | Planned windows. |
| GET | `/api/devops/change-risk` | devops | — | Risk view. |
| GET | `/api/devops/release-notes` | devops | — | Weekly notes from closed CHGs. |

**Manual / webhook body** (`parsedChangeWebhook`):

```json
{
  "title": "required",
  "service": "payments-api",
  "repo": "acme/payments",
  "sha": "abc123",
  "project_id": 0,
  "project_code": "",
  "pr_number": 42,
  "pr_url": "https://github.com/acme/payments/pull/42",
  "previous_sha": "",
  "author": "ada",
  "summary": "",
  "pipeline_url": "",
  "change_type": "standard",
  "status": "implementing",
  "watch_minutes": 30,
  "assignee_user_id": 12,
  "priority": "medium",
  "risk_level": "low",
  "impact": "",
  "backout_plan": "",
  "planned_start": "2026-09-25T10:00",
  "planned_end": "2026-09-25T11:00",
  "cab_window_start": "",
  "cab_window_end": ""
}
```

Omit `environment` so `service_map` can fill service / project / env. If `repo` or `sha` is empty on a **manual** POST, the API sets `repo=manual` and `sha=manual-{nano}`. Assignee must be a portal user.

---

## DevOps — Services (CMDB-lite)

| Method | Path | Auth | Body / query | What it does |
| --- | --- | --- | --- | --- |
| GET | `/api/devops/services` | devops | `project_id`, `environment`, `q` | Catalog used by the CHG dropdown. |
| POST | `/api/devops/services` | manager | `{ name, project_id, environment, repo, … }` | Create / upsert. |
| GET | `/api/devops/services/:id` | devops | — | One service. |

---

## DevOps — Incidents, problems, runbooks

| Method | Path | Auth | Body / query | What it does |
| --- | --- | --- | --- | --- |
| GET | `/api/devops/incidents` | manager | `project_id`, `environment`, `status`, `source`, `q`, `closed` | List + `teams` + `team_members_by_team` + `callers` + `categories` + SLA. `closed=N` returns every open incident, the newest N closed ones and `closed_total`. |
| GET | `/api/devops/incidents?mode=preview` | manager | — | Next `incident_number`. |
| POST | `/api/devops/incidents` | manager | `{ title, severity, source, request_id, caller_user_id, category, subcategory, parent_incident_id, … }` | Manual INC. `request_id` optional. Sets P1–P4 SLA clocks. |
| GET | `/api/devops/incidents/:id` | manager | — | Incident plus `rollback`, `review`, `postmortem`, `journal`, children, SLA, and `can_update` for the caller. |
| PATCH | `/api/devops/incidents/:id` | manager | status / owner / catalogs / conference | Update. In Progress meets response SLA; Resolved meets resolve SLA. |
| PATCH | `/api/devops/incidents/:id/fields` | write on the project | `{ changes: { field: { from, to } } }` | Save only the named fields. If a stored value is no longer `from`, nothing is saved and the answer is 409 with `conflicts` and the current `incident`. Finishing states are refused here. |
| POST | `/api/devops/incidents/:id/acknowledge` | write on the project | — | Acknowledge. 409 once the incident is finished. |
| POST | `/api/devops/incidents/:id/silence` | write on the project | `{ minutes }` (1–1440) | Silence the alert behind this incident. |
| GET | `/api/devops/incidents/:id/context` | read on the project | — | `on_call`, `runbooks`, `gate_approvals`, `rollbacks`, `owners`, the saved `review`, `can_review`, and `unavailable` naming anything that could not be read. |
| POST | `/api/devops/incidents/:id/resolve` | write on the project | `{ note }` | Resolve. Needs an owner and a recovery note. Refused if already resolved, closed, or cancelled. |
| GET | `/api/devops/incidents/:id/similar` | read on the project | — | Up to three past resolved incidents that match by rules, with why, recovery note, linked change and minutes to resolve, plus a `known_error` with a workaround when there is one. |
| POST/DELETE | `/api/devops/incidents/:id/recent-changes/:changeId/not-cause` | write on the project | — | Remember that a change is not the cause and unlink it if it was suspected, or take that back. Rows from `recent-changes` carry `ruled_out`. |
| POST/DELETE | `/api/devops/incidents/:id/similar/:otherId/not-relevant` | write on the project | — | Hide a match from this incident for everyone, or bring it back. |
| GET/POST | `/api/devops/incidents/:id/documents` | manager | multipart `file` | List or upload a file to the Incidents S3 bucket. Metadata only in Postgres. |
| GET/DELETE | `/api/devops/incidents/:id/documents/:docId` | manager | — | Download or remove. Download streams from S3. |
| GET/POST | `/api/devops/incidents/:id/journal` | manager | `{ kind, body }` | Work note (`work_note`) or customer comment (`comment`). |
| GET/POST | `/api/devops/incidents/:id/review` | manager | — | Read or generate a PIR draft from the INC timeline. Does not create a new ticket. Completed reviews are left alone. |
| POST | `/api/devops/incidents/:id/rollback` | manager | — | Record emergency CHG to the linked change `previous_sha`. Does not apply. |
| GET | `/api/devops/incident-workspace` | devops | — | Shared major-incident notes plus generated `review`. |
| POST | `/api/devops/incident-workspace` | manager | `{ incident_id, generate: true }` or postmortem fields, optional `expected_updated_at` | Generate a draft or save notes on the same INC. 409 with the latest `postmortem` if someone saved since `expected_updated_at`. |
| GET | `/api/devops/itsm-catalog` | devops | — | Caller categories and default SLA policy (P1 15m/4h … P4 8h/120h). |
| GET | `/api/devops/problems` | devops | — | Problem records. |
| POST | `/api/devops/problems` | manager | problem fields | Create. |
| GET | `/api/devops/problems/:id` | manager | — | Detail + journal + linked KB. |
| GET/POST | `/api/devops/problems/:id/documents` | manager | multipart `file` | List or upload a file to the Incidents S3 bucket. |
| GET/DELETE | `/api/devops/problems/:id/documents/:docId` | manager | — | Download or remove. |
| POST | `/api/devops/problems/:id/journal` | manager | `{ kind, body }` | Work note or customer comment. |
| POST | `/api/devops/problems/:id/knowledge` | manager | — | Publish a KB article from a known error. |
| POST | `/api/devops/incidents/:id/knowledge` | reviewer | — | Draft an article from a finished incident. Returns the same article if there is one. |
| POST | `/api/requests/describe` | signed-in | `{ text, project_id? }` | Match a description to an approved template and allowed values. Saves nothing. |
| DELETE | `/api/workspace/away` | signed-in | — | Hide "Since you were last here" until the next time away. |
| GET | `/api/devops/knowledge` | devops | — | Knowledge articles. One from an incident is listed only for people who can open that incident. |
| GET | `/api/devops/knowledge/:id` | devops | — | One article. |
| PATCH | `/api/devops/knowledge/:id` | reviewer | `{ title?, body?, published? }` | Edit, publish or return to draft an article made from an incident. |
| GET | `/api/devops/runbooks` | devops | — | List. |
| POST | `/api/devops/runbooks` | manager | `{ title, body, service }` | Create. |
| GET/PATCH/DELETE | `/api/devops/runbooks/:id` | devops / manager | — | One runbook. |

---

## DevOps — Health, SLO, watcher input

| Method | Path | Auth | Query / body | What it does |
| --- | --- | --- | --- | --- |
| GET | `/api/devops/health` | devops | `project_id`, `environment` | Watch window, baseline vs latest, SLO, live-vs-CHG drift, rollback hint, DORA. |
| GET/POST | `/api/devops/slos` | devops / manager | SLO object | List or create an SLO. |
| GET/POST | `/api/devops/alert-suggestions` | devops / write on the project | GET: `project_id`, `environment`. POST: `{ id, reject, reason }` | Alert rule changes suggested from the last 90 days, with the evidence. POST turns one down with a reason, or offers it again. It never changes the monitoring tool. |

Watcher samples also arrive on `POST /api/webhooks/watch-metrics` (below). The scheduler runs about every two minutes.

---

## DevOps — Promotions, rollback, freezes, on-call

| Method | Path | Auth | Body | What it does |
| --- | --- | --- | --- | --- |
| GET | `/api/devops/promotions` | devops | — | Pending promotions. |
| POST | `/api/devops/promotions` | manager | `{ request_id, to_env, acknowledge? }` | Promote. Success includes the hop `change`. May return **428** until `high_risk_merge_acknowledged`. |
| POST | `/api/devops/promotions/:id/...` | manager | — | Per-promotion actions (ack / apply). |
| GET | `/api/devops/rollback-console` | devops | — | Rollback candidates. |
| POST | `/api/devops/rollback-console` | manager | target | Execute rollback. |
| GET/POST | `/api/devops/freezes` | manager | `{ starts_at, ends_at, reason }` | Change freeze window. |
| GET/POST | `/api/devops/oncall` | devops | rotation | Older rotation read. The calendar uses `/api/oncall/*` below. |

### On-call calendar

| Method | Path | Auth | Body / query | What it does |
| --- | --- | --- | --- | --- |
| GET | `/api/oncall/days` | session, operations | month | Days, teams, and who is on each day. Names only. |
| GET | `/api/oncall/team-members` | session, operations | `team_id` | `{ members: [{ user_id, name }] }`. No email. |
| GET/POST/DELETE | `/api/oncall/project-teams` | session, operations | `{ project_id, team_id }` | Attach or remove a team from a project’s call. DELETE sends JSON. |
| POST | `/api/oncall/roster` | admin, DevOps manager, or team manager | `{ team_id, user_ids }` | Replace that team’s rotation order. |
| POST | `/api/oncall/covers` | session, operations | cover fields | Ask someone to cover a date. Notifies that person. |
| POST | `/api/oncall/covers/decision` | the person asked | `{ id, decision }` | Approve or decline. Notifies the person who asked. |

### Maintenance windows

`/api/maintenance/notices` is the older preview / approve / publish / cancel notice. Mutating actions require an admin. The screens use `/api/maintenance/windows`.

| Method | Path | Auth | Body | What it does |
| --- | --- | --- | --- | --- |
| GET | `/api/maintenance/windows` | session | — | Windows the caller created, manages, or (admin / DevOps manager) all of them. |
| POST | `/api/maintenance/windows` | session | project, environment, service, team, owner, change number, optional incident, start, end, impact, description | Creates `pending_manager`. Fails when the creator has no `manager_id`. Notifies the creator and that manager. |
| GET | `/api/maintenance/windows/:id` | session | — | One window plus `can_decide`. |
| POST | `/api/maintenance/windows/:id/decision` | the current approver | `{ decision: approve \| reject }` | Manager, then DevOps manager (`is_manager` only), then admin. Creator cannot decide. |

### IAM access

Stored in Postgres (`iam_access_requests`, `iam_grants`, `iam_audit_events`, `iam_evaluations`). Requests and grants survive an API restart; evaluations are kept until their TTL expires. Numbers look like `AR-…`.

| Method | Path | Auth | What it does |
| --- | --- | --- | --- |
| GET | `/api/devops/iam` and `/api/devops/iam/summary` | devops | Overview counts and rows. |
| POST | `/api/devops/iam/access-requests` | devops | Submit. Status `PENDING_DEVOPS_APPROVAL`. |
| POST | `/api/devops/iam/access-requests/evaluate` | devops | Policy check. |
| GET | `/api/devops/iam/approvals` | DevOps approver | Queue. |
| POST | `/api/devops/iam/approvals/:id/decision` | DevOps approver, not the requester | `approved` starts `PROVISIONING` and the access-file workflow. `rejected` stops it. |
| POST | `/api/webhooks/iam-access` | callback secret | Records the grant and notifies the requester after the file is applied. |
| GET | `/api/devops/iam/access-grants` | devops | Grants recorded since this process started. |
| GET | `/api/devops/iam/audit-events` | devops | Timeline. |
| GET | `/api/devops/iam/policy` | devops | Policy document. |

---

## DevOps — Deploy intelligence

| Method | Path | Auth | Body / query | What it does |
| --- | --- | --- | --- | --- |
| GET | `/api/devops/deploy-intelligence` | devops | — | Catalog of onboarded repos + open PRs + briefs. |
| GET/POST | `/api/devops/deploy-intelligence/repos` | devops / manager | `{ owner, repo, … }` | List or onboard a GitHub repo. Open PRs are fetched even if the repo is not a GitOps project. |
| POST | `/api/devops/deploy-intelligence/suggest-ticket` | manager | PR identity | Suggest an infra ticket from a PR. |
| POST | `/api/devops/deploy-intelligence/protect-branch` | manager | `{ owner, repo, branch }` | Apply branch protection so the `OpsTrellis/deploy-intel` check is required. |

Check run name stays `OpsTrellis/deploy-intel`.

---

## DevOps — GitOps and projects

| Method | Path | Auth | What it does |
| --- | --- | --- | --- |
| GET | `/api/devops/gitops/projects` | devops | Mapped GitOps projects. |
| GET | `/api/devops/gitops/preview` | devops | Preview `request.json` for a ticket. |
| GET | `/api/devops/gitops/manage` | devops | Management payload. |
| POST | `/api/devops/gitops/manage/projects` | manager | Create mapping. |
| PATCH | `/api/devops/gitops/manage/projects/:id` | manager | Update mapping. |
| POST | `/api/devops/gitops/manage/project-files` | manager | Add a tracked file. |
| POST | `/api/devops/gitops/manage/access` | manager | Grant GitOps access. |
| DELETE | `/api/devops/gitops/manage/access/:id` | manager | Revoke access. |
| GET | `/api/devops/projects` | devops | Project catalog. |
| POST | `/api/devops/projects` | manager | Create. |
| GET/PATCH | `/api/devops/projects/:id` | devops / manager | Detail / update. |
| POST | `/api/devops/projects/bulk` | manager | Bulk create/update. |
| POST | `/api/devops/projects/team-access/bulk` | manager | Bulk team grants. |
| GET | `/api/devops/project-dependencies` | devops | Edges between projects/services. |
| GET/POST | `/api/devops/templates` | devops | Same template catalog as Admin. |
| GET/PUT/DELETE | `/api/devops/templates/:id` | devops | One template. |

---

## DevOps — Kubernetes

Reads require Kubernetes **Read** on the project. Writes (onboard, and the restart, scale and resume commands) require **Write** on that project. Access is the lower of the group level and the project link in Portal Access, then the higher result across the person’s groups. An admin can read and write every project. A DevOps manager flag does not grant Write. `GET /api/devops/k8s-clusters` with no project returns only projects the caller can read.

| Method | Path | What it does |
| --- | --- | --- |
| GET/PUT | `/api/admin/teams/:id/k8s-access` | Admin. Group `k8s_access` (`none`, `read`, `write`) and each linked project’s level. |
| GET/POST | `/api/devops/k8s-connections` | List connections the caller can read, or onboard one. POST requires Write and encrypts pasted secrets at rest; `secret_ref` resolves on the server only. GET returns `k8s_access` and `auth_modes_by_cloud`. |
| POST | `/api/devops/k8s-connections/test` | Validate HTTPS endpoint, trust JSON, and secret ref before save. Requires Write. |
| GET | `/api/devops/k8s-overview` | Cross-cluster summary. |
| GET | `/api/devops/k8s-clusters` | Cluster list. |
| GET | `/api/devops/k8s-cluster-detail` | One cluster. |
| GET | `/api/devops/k8s-workloads` | Deployments / statefulsets / jobs. |
| GET | `/api/devops/k8s-rollout-detail` | One rollout. |
| GET | `/api/devops/k8s-pods` | Pods. |
| GET | `/api/devops/k8s-pod-detail` | One pod. |
| GET | `/api/devops/k8s-activity` | Recent cluster activity. |
| GET | `/api/devops/k8s-pod-exec-profile` | Exec policy for a pod. |
| GET | `/api/devops/k8s-logs` | Log query. |
| GET | `/api/devops/k8s-log-stream` | Stream. |
| GET | `/api/devops/k8s-log-attach` | Attach to a stream. |
| GET | `/api/devops/k8s-services` | Services. |
| GET | `/api/devops/k8s-ingresses` | Ingresses. |
| GET | `/api/devops/k8s-ingress-detail` | One ingress. |
| GET | `/api/devops/k8s-secrets` | Secret names (not values). |
| GET | `/api/devops/k8s-configmaps` | ConfigMaps. |
| GET | `/api/devops/k8s-storage` | PVCs / storage classes. |
| GET | `/api/devops/k8s-events` | Events. |
| GET | `/api/devops/k8s-certificates` | Certs. |
| POST | `/api/devops/k8s-workload-actions` | Answers with the `kubectl` command to restart, scale or resume. Nothing is sent to the cluster. Requires Write. Freeze returns 409. |
| POST | `/api/devops/k8s-terminal-launch` | Always 501. There is no terminal. |
| GET | `/api/devops/k8s-terminal-session` | Always 501. There is no terminal. |
| GET | `/api/devops/k8s-terminal-attach` | Always 501. There is no terminal. |
| POST | `/api/devops/k8s-terminal-command` | Always 501. There is no terminal. |

---

## DevOps — operations extras

| Method | Path | Auth | What it does |
| --- | --- | --- | --- |
| GET | `/api/devops/ops-command-center` | devops | Combined ops snapshot. |
| GET | `/api/devops/environment-drift` | devops | Drift vs desired. |
| POST | `/api/devops/environment-drift/fix` | manager | Apply a drift fix. |
| GET | `/api/devops/cost-digest` | devops | Cost rollup. |
| GET | `/api/devops/service-heatmap` | devops | Hot services. |
| GET | `/api/devops/identity` | devops | Static-key flags, configured `workload_role` / `gcp_service_account`, `last_exchange` (no secrets), and recent OIDC findings. |
| GET | `/api/devops/previews` | devops | Ephemeral preview environments and estimated cost. Merge graduates a standard CHG; close without merge cancels. |
| POST | `/api/devops/changes/:id/rollout` | manager | `{ stage: canary|10|50|100 }` progressive delivery. |
| GET | `/api/devops/scorecards` | devops | Service scorecards from the catalog + CHG/INC/SLO + live-vs-CHG drift. |
| GET | `/api/devops/environment-catalog` | devops | Environment catalog for accessible projects. Query `project_id` optional. Rows include type, linked cloud account, default cluster/region, owners, and active freeze from `deployment_freezes`. |
| PATCH | `/api/devops/environment-catalog` | manager | Update `project_environments` metadata for a project env: `project_id`, `environment`, optional `env_type`, `default_region`, `default_cluster_name`, `owners[]`, `cloud_account_id`, or `clear_cloud_account`. Audited as `environment_catalog_update`. |
| GET | `/api/devops/guarded-action-context` | devops | Pre-flight context for NF-05 day-2 confirms. Query: `action` (`restart`, `scale`, `resume`, `promote`, `rollback`, `disable_cloud_account`) plus action-specific ids (`project_id`, `workload_name`, `image`, `environment`, `request_id`, `cloud_account_id`). Returns `can_act`, optional `block_reason`, freeze, open incidents, delivery SHA, and warnings. Manager-only actions set `can_act=false` for non-managers. |
| GET | `/api/devops/resource-context` | devops / manager | NF-07 read-only aggregator for ticket, change, and cloud resource detail panels. Query: `kind` (`ticket`, `change`, `cloud_resource`) and numeric `id`. Returns delivery (when applicable), environment catalog slice, freeze, open incidents, read-only guarded-action hints, last 5 operator events, and optional `partial_errors` per block. `ticket` and `change` require manager; `cloud_resource` requires devops user with inventory access. |
| GET | `/api/devops/operator-activity` | devops | Append-only DevOps operator audit (`devops_operator_audit_log`). Query: `project_id`, `environment`, `resource_type` + `resource_id`, `limit`, `offset`. No secrets in payloads. Scoped to visible projects. |
| GET | `/api/devops/cloud/accounts` | devops | Cloud accounts for teams the user belongs to. No secrets in response. |
| POST | `/api/devops/cloud/accounts` | manager (member of target devops team) | Onboard **AWS, Azure, or GCP** with provider-specific trust fields (`role_arn`, optional `external_id`, or `static_ref` env name). Runs server connection test on create. Credentials stay on server. |
| GET | `/api/devops/cloud/accounts/:id` | devops | Account detail if user's DevOps team matches `team_slug`. |
| PATCH | `/api/devops/cloud/accounts/:id` | manager (same team) | Update `display_name`, `environments`, `status` (`disabled` / re-enable), or rotate trust (`auth_mode`, `role_arn`, `external_id`, `secret_ref`, optional `retest`, default true). Trust updates audit as `cloud_account_trust_update`. |
| POST | `/api/devops/cloud/accounts/:id/test` | manager (same team) | Server-side connection test (AWS STS when host creds exist; Azure/GCP/AWS validate trust inputs). Sets `connected` or `error` with generic client message. |
| GET | `/api/admin/cloud/accounts` | admin | Read-only catalog of all onboarded accounts. |
| GET | `/api/devops/cloud/resources` | devops | Paginated read-only inventory for **`cloud`** (`aws` / `azure` / `gcp`). Rows limited to **DevOps teams the user belongs to**. When accounts exist for that cloud, only **connected** account IDs for those teams appear. Query: `team`, `account_id`, `environment`, `region`, `q`, `project_id`, `page`, `limit`. With `account_id`, response may include **`account_context`** (status + message for disabled / not onboarded). |
| GET | `/api/devops/cloud/resources/:id` | devops | Single inventory row if `team_slug` is visible to the user. Includes **`onboarded_account_id`**, optional **`catalog_links`**, and **`account_context`**. |

**DevOps UI (no extra API):** Account-scoped inventory landing is `/cloud-resources/account?cloud=&account_id=` — it calls the same list endpoint with `account_id` set. See [FEATURES.md](./FEATURES.md) § Cloud workspace.
| GET | `/api/devops/evidence` | devops | Evidence pack. `?format=md` downloads Markdown. |
| GET | `/api/devops/policies` | devops | Stored Rego deny rules. |
| POST | `/api/devops/policies` | manager | `{ name, target, rego }` target `change` or `request`. A line compares one value with `==`, `!=`, `>=`, `<=`, `>` or `<`, for example `input.risk == "high"` or `input.hour >= 18` (UTC). |
| GET | `/api/devops/credential-audit` | devops | Cloud key audit. |
| POST | `/api/devops/expiry-tracker/actions` | manager | Act on expiring credentials. |
| GET/POST | `/api/devops/access-overrides` | manager | Time-boxed extra access. |
| DELETE | `/api/devops/access-overrides/:id` | manager | End an override. |
| GET | `/api/devops/retry-center` | devops | Failed notify / webhook retries. |
| POST | `/api/devops/retry-center/:id` | manager | Retry one. |
| GET/PATCH | `/api/devops/notification-settings` | manager | Slack/email routing. |
| GET/PATCH | `/api/devops/assistant` | manager | `PATCH { enabled, hourly_limit, written_briefs? }`. Written answers and written summaries on or off, hourly limit per person, weekly use and ratings. |

---

## Inbound webhooks

All of these reject unsigned bodies with **401**. Prefer `X-CI-Secret` for CI and `X-Hub-Signature-256` for GitHub-style HMAC.

### `POST /api/webhooks/iam-access`

Secret: `IAM_ACCESS_CALLBACK_SECRET`. Called by the access-file workflow after apply. This is the only step that records the IAM grant and emails the requester. A request left in `PROVISIONING` has not been granted yet.

### `POST /api/webhooks/change`

Secret: `CHANGE_WEBHOOK_SECRET` (also accepts `CI_WEBHOOK_SECRET` and inbound sources of kind `change`).

Creates or updates a Change Request. Idempotent on `repo + sha + environment`.

Call this from application CI after merge to `main`. Omit `environment` so the service catalog can fill it. Same SHA + repo + resolved env updates the existing CHG.

See the **Manual / webhook body** above. Extra fields CI usually sends: `files[]` (optional; not on the DevOps form), `sbom_url`, `attestation_url`, `image_digest`, `signed`, `provenance`, `cost_delta_usd`, `cost_monthly_after`, `infracost_report`.

### `POST /api/webhooks/alerts`

Secret: `ALERT_WEBHOOK_SECRET` (plus `CI_WEBHOOK_SECRET` and inbound sources of kind `alert` / `grafana` / `alertmanager` / `generic_log`).

Accepts Grafana, Alertmanager, or a generic `{ fingerprint, severity, title, message, service, environment, status, labels }` body. Firing with the same fingerprint updates the same INC. Resolving marks it resolved. If a CHG for that service is still in its watch window, `suspected_change_id` is set. Labels `pagerduty_incident` / `grafana_alert_uid` / `opsgenie_alert` / `zenduty_incident` attach the IRM id.

One call can carry many alerts, and each has its own entry in `results`. **500** means at least one could not be saved, so the sender should try again; saved ones only update the same incident. **207** means some were refused, **403** all of them.

### `POST /api/devops/external-status/ingress/aws-health` and `…/azure-service-health`

Secret: `X-CI-Secret` with the value of a webhook that has the **Outside status** use, or `EXTERNAL_STATUS_INGRESS_SECRET`. Other webhook secrets are refused. Add `?provider_id=` with the number of the provider in Outside status.

### `POST /api/webhooks/irm` and `/api/webhooks/irm/:provider`

Same alert secrets. PagerDuty, Grafana IRM, Opsgenie, or Zenduty payloads create a matching INC on first event, then ack/resolve the same fingerprint. Dedicated aliases: `/api/webhooks/pagerduty`, `/api/webhooks/zenduty`. OpsTrellis writes back on DevOps incident PATCH when `PAGERDUTY_API_KEY` / `GRAFANA_IRM_URL` / `OPSGENIE_API_KEY` / `ZENDUTY_API_KEY` are set.

### `POST /mcp` and `GET /mcp`

JSON-RPC MCP. Auth: Bearer session token or API key. Read tools: `list_changes`, `get_change`, `list_incidents`, `get_incident`, `ask_catalog`, `health_for_service`, `list_identity_findings`, `list_tickets`, `get_ticket`, `list_scorecards`. `get_change` returns `{ change, blast_radius, drift, rollback }`. `ask_catalog` cites catalog IDs, uses only records the caller may open, and never applies. `get_incident` includes rollback and the generated review. Write tools (`GET /mcp` `write_tools`): `comment_incident`, `request_rollback`. Same freeze/CAB as the portal; terraform/kubectl apply is refused. `GET /mcp` is the discovery document.

### `POST /api/webhooks/flags`

Same change secrets. LaunchDarkly / Unleash / Flagsmith style JSON. Creates a `flag` CHG.

### `POST /api/otlp/v1/metrics` and `POST /v1/metrics`

Change or alert secrets. OTLP JSON `resourceMetrics` or `{ service, p95_ms, error_ratio }`. Updates watching CHGs and `service_metric_latest`.

### `POST /api/webhooks/watch-metrics`

Secret: same family as alerts / CI.

Pushes `{ service, environment, latency_ms, error_rate, … }` samples into `change_watch_samples` for the Health watcher.

### `POST /api/webhooks/ci`

Secret: `CI_WEBHOOK_SECRET` in `X-CI-Secret`. Refused with **401** when it is not set on the API.

Infra pipeline events: Terraform plan, Infracost, apply success/fail. Attached to an infra **request**, not a CHG.

### `POST /api/webhooks/github`

Secret: `GITHUB_WEBHOOK_SECRET`. GitHub signs each event with it (`X-Hub-Signature-256`). With no secret set, or a wrong signature, the answer is **401** and nothing is saved.

Set it up in GitHub under **Settings → Webhooks**: content type `application/json`, the same secret, and the **Pull requests** and **Pushes** events. Set the secret in the API's settings first. The same event sent twice is handled once. Bodies over 5 MB get 413.

PR opened/synced/closed → Deploy intel change brief + `OpsTrellis/deploy-intel` check run.

### `POST /api/webhooks/slack` / `POST /api/webhooks/teams`

ChatOps commands. Slack messages are checked with `SLACK_SIGNING_SECRET`, Teams outgoing webhooks with `TEAMS_OUTGOING_SECRET`. A relay may send `CHATOPS_SECRET` in `X-ChatOps-Secret`. Anything else is **401**, also when no secret is set.

`oncall` and `impact` work for everyone in the chat. `ack`, `freeze`, `unfreeze <number>` and `approve` need a signed message from a person listed in `CHATOPS_USERS` (`U012ABCDEF=portal-username,…`), follow that person's portal role and projects, and are recorded under their name. A relay cannot use them.

---

## DevOps — Kubernetes Failure Recorder (SRE-FR-01)

Operations section. UI: `/k8s-failures`. Collector uses a revocable bearer token (not a user session) on ingest. Outbound TLS HTTPS only.

| Method | Path | Auth | What it does |
| --- | --- | --- | --- |
| GET | `/api/devops/k8s-failures` | devops | Home: summary, collectors, failures for `project_id`. |
| GET | `/api/devops/k8s-failures/failures` | devops | Filtered failure list. |
| GET | `/api/devops/k8s-failures/failures/:id` | devops | Detail with evidence, correlations, evidence-based summary. Cross-project access denied. |
| POST | `/api/devops/k8s-failures/ingest` | collector token **or** devops | Single object or `{ items: [...] }` batch. Namespace must match collector allowlist. |
| GET/POST | `/api/devops/k8s-failures/collectors` | devops (admin, manager, or operator) | List or register collector (token shown once). Requires concrete `environment`, `cluster_uid`/`cluster_name`, namespace allowlist, and **`owner_team_id` with membership**. Optional `connection_id` must match project/env. Create returns `lifecycle_status=awaiting_collector` and `connection_tested=false` — never Connected. |
| GET/POST/DELETE | `/api/devops/k8s-failures/collectors/:id` | devops (admin, manager, or operator) | Detail, heartbeat, remove (revokes token). |
| POST | `/api/devops/k8s-failures/collectors/:id/rotate-token` | devops (admin, manager, or operator) | Issue new token; previous hash revoked. |
| GET | `/api/devops/k8s-failures/collectors/:id/install` | devops | Install YAML for the outbound collector. |
| GET | `/api/devops/k8s-failures/manifest` | devops | Permission manifest (optional `capture_logs=true`). |
| GET | `/api/devops/k8s-failures/mapping-preview` | devops | `project_id`, `environment`, `namespaces` → suggested namespace→service mappings plus Service inventory options. Suggestions are not persisted until collector save. |
| POST | `/api/devops/k8s-failures/seed-fixtures` | devops (admin, manager, or operator) | Acceptance fixtures. **Hard-disabled when `APP_ENV` is production**, and also forbidden for production target environments. Optional `ALLOW_K8S_FAILURE_FIXTURES=false` disables in non-prod too. |
| POST | `/api/devops/k8s-failures/failures/:id/incident-link` | devops | Link existing internal incident. |
| POST | `/api/devops/k8s-failures/failures/:id/create-incident` | devops | Create draft internal incident. |
| POST | `/api/devops/k8s-failures/failures/:id/investigation` | devops | Set investigation status (`open`/`reviewed`/`linked`/`closed`). |

Legacy `/api/sre/failures*` still works and bridges new writes into this recorder.

Collector packaging: `workers/kfr-collector/`, `helm/kfr-collector/`.

---

## DevOps — Cloud Connectivity Investigator (CLOUD-NET-01)

Infrastructure section. UI: `/connectivity`. Aliased under `/api/devops/connectivity/*`. Agents use `X-Connectivity-Agent-Token` (or Bearer agent token), not a user session. Outbound TLS HTTPS only; agents pull expiring signed jobs (no inbound listener).

| Method | Path | Auth | What it does |
| --- | --- | --- | --- |
| GET | `/api/connectivity` | devops | Home: summary cards, recent runs, agents, saved pairs for `project_id`. |
| GET | `/api/connectivity/capabilities` | devops | Provider capability manifests (agent/AWS/Azure/GCP). |
| POST | `/api/connectivity/previews` | devops | Preview plan: source agent, destination, protocol, port, mode. Returns `plan_hash`, gaps, charge warning. |
| GET/POST | `/api/connectivity/runs` | devops | List runs or start from `preview_id` + `plan_hash` (202). Idempotency-Key supported. Rate-limited per destination. Paid analysis needs `X-Connectivity-Approve: 1`. |
| GET | `/api/connectivity/runs/:id` | devops | Phase results, config snapshots, activity. Cross-project denied. |
| POST | `/api/connectivity/runs/:id/cancel` | devops | Cancel; preserves completed evidence. |
| GET | `/api/connectivity/runs/:id/compare` | devops | Compare with prior run only when endpoints and mode match. |
| POST | `/api/connectivity/runs/:id/incident-link` | devops | Link existing internal incident. |
| POST | `/api/connectivity/runs/:id/create-incident` | devops | Create internal incident and attach diagnostic evidence. |
| POST | `/api/connectivity/runs/:id/save-pair` | devops | Save endpoint pair for re-run. |
| GET/POST | `/api/connectivity/agents` | devops | List or register probe agent (token shown once). |
| GET | `/api/connectivity/agents/:id` | devops | Agent detail. |
| GET | `/api/connectivity/agents/:id/install` | devops | Install instructions for outbound agent. |
| GET/POST | `/api/connectivity/endpoints` | devops | Catalogue / allowlist destinations. |
| GET/DELETE | `/api/connectivity/endpoints/:id` | devops | Fetch or remove an allowlist entry. |
| POST | `/api/connectivity/seed-fixtures` | devops | Non-prod fixtures only; hard-disabled in production runtime. |
| POST | `/api/connectivity/agent/heartbeat` | agent token | Heartbeat. |
| GET | `/api/connectivity/agent/jobs` | agent token | Claim next signed expiring job. |
| POST | `/api/connectivity/agent/jobs/:id/result` | agent token | Submit DNS/TCP/TLS phase observations. |

Agent packaging: `workers/connectivity-agent/`, `helm/connectivity-agent/`.

---

## DevOps — Resource Cleanup Lifecycle (CLOUD-RCL-01)

Infrastructure section. UI: `/cleanup`. Aliased under `/api/devops/cleanup/*`. Discovery + review always on; execution needs dual kill-switch.

| Method | Path | Auth | Purpose |
| --- | --- | --- | --- |
| GET | `/api/cleanup` | devops (read) | Scorecards, charts, coverage, onboarded accounts, runs, candidates, plans. Query `demo=1` returns sample `demo_candidates` separately (Show sample resources); fixtures stay out of scorecards/charts. |
| GET | `/api/cleanup/accounts` | devops (read) | Onboarded cloud accounts available for manual scan. |
| GET/POST | `/api/cleanup/runs` | devops (POST = write) | List runs or start **manual** account/region/rule scan. |
| GET | `/api/cleanup/runs/:id` | devops (read) | Run detail + per-account/region coverage + candidates from that run. |
| POST | `/api/cleanup/scan` | devops (write) | Legacy unscoped scan (prefer `/runs`). |
| POST | `/api/cleanup/seed-fixtures` | devops (write) | Non-prod sample resources only. |
| GET | `/api/cleanup/candidates` | devops (read) | List candidates (`state`, `cleanup_run_id` optional). |
| GET | `/api/cleanup/candidates/:id` | devops (read) | Detail with dependency checks and ownership decisions. |
| POST | `/api/cleanup/candidates/:id/decision` | devops (write) | `keep` / `investigate` / `assign` / `retire` (+ optional `safety_confirmations`, `expected_updated_at` optimistic lock). Retire needs `iac_unmanaged`, `activity_reviewed`, and `irreversible_effect`. |
| POST | `/api/cleanup/candidates/bulk-decision` | devops (write) | Bulk `assign` or `investigate` (no destructive bulk). |
| GET/POST | `/api/cleanup/plans` | devops (POST = write) | List or create immutable retirement plan (requires irreversibility ack). |
| GET | `/api/cleanup/plans/:id` | devops (read) | Plan detail + candidates + execution attempts. |
| POST | `/api/cleanup/plans/:id/preflight` | devops (write) | Recheck attachments, ownership, holds, evidence freshness. |
| POST | `/api/cleanup/plans/:id/approve` | devops (write) | Separate approver (default policy) marks plan approved. |
| POST | `/api/cleanup/plans/:id/cancel` | devops (write) | Cancel plan before/during review (not while executing). |
| POST | `/api/cleanup/plans/:id/execute` | devops (write) | Requires `CLEANUP_EXECUTION_ENABLED` + `confirm_phrase=DELETE`. Mode `simulate` default (no inventory retire); live needs `CLEANUP_LIVE_DELETE`. Optional `Idempotency-Key`. Partial re-execute skips already succeeded / `simulation_completed` candidates. |
| POST | `/api/cleanup/plans/:id/verify-savings` | devops (write) | Bill-verified savings after live provider-verified completion (not after simulate-only drills). |
| GET/POST | `/api/cleanup/schedules` | devops (POST = write) | Discovery schedule UI always available; worker runs only when auto-scheduling is enabled in configuration. |

---

## DevOps — Cost analysis

UI: `/cost` and its subpages. Routes under `/api/cost/` require a DevOps user. Reads follow the projects the user can see. Writes that change connections, imports, allocation rules, budgets, recommendation decisions, or Kubernetes bindings require **Cost operate** on the project. Common query parameters are `basis`, `currency`, `from`, and `to`.

| Method | Path | Auth | Purpose |
| --- | --- | --- | --- |
| GET | `/api/cost/overview` | devops | Operating bill, forecast, budget remaining, savings, trend, and attention items. |
| GET | `/api/cost/tree` | devops | Project and cloud-account tree. |
| GET | `/api/cost/projects` | devops | Same project tree. |
| GET | `/api/cost/projects/:id` | devops | Dashboard for one project. |
| GET | `/api/cost/cloud-accounts/:id/dashboard` | devops | Dashboard for one cloud account. |
| GET | `/api/cost/explorer` | devops | Billed lines. Optional filters: `service`, `region`, `account`, `team`, `family`, `portal_service`. |
| GET | `/api/cost/export` | devops | CSV export of billed lines. |
| GET | `/api/cost/service` | devops | Spend for one service. |
| GET/POST | `/api/cost/allocation-rules` | devops (POST = Cost operate) | List or create allocation rules. |
| DELETE | `/api/cost/allocation-rules/:id` | Cost operate | Delete an allocation rule. |
| GET/POST | `/api/cost/budgets` | devops (POST = Cost operate) | List or create budgets. |
| DELETE | `/api/cost/budgets/:id` | Cost operate | Delete a budget. |
| GET | `/api/cost/anomalies` | devops | Spend anomalies. |
| GET | `/api/cost/recommendations` | devops | Recommendations and non-overlapping savings. `?calc=` filters to one `CALC-COST` ID. |
| POST | `/api/cost/recommendations/:calc_id` | Cost operate | Recommendation action such as `review`, `accept`, `dismiss`, or `link`. Acceptance does not execute a change. |
| GET | `/api/cost/savings` | devops | Savings summary. |
| GET | `/api/cost/calculations/:calc_id` | devops | One stored calculation. The assistant may cite stored calculation IDs only. |
| GET | `/api/cost/configuration` | devops | Data sources, connections, ingest history, allocation rules, the AI sharing policy (`ai`), and the redaction summary (`ai_proof`). |
| GET/POST | `/api/cost/connections` | devops (POST = Cost operate) | List connections or enable cost collection for a cloud account. |
| GET | `/api/cost/connections/:id` | devops | One connection. |
| GET | `/api/cost/connections/:id/dashboard` | devops | Connection dashboard. |
| GET | `/api/cost/connections/:id/export` | devops | CSV export for that account. |
| GET | `/api/cost/connections/:id/batches` | devops | Ingest history for the connection. |
| POST | `/api/cost/connections/:id/import` | Cost operate | Import billed lines. |
| POST | `/api/cost/connections/:id/fixture` | Cost operate | Import sample billing data. |
| POST | `/api/cost/connections/:id/test` | Cost operate | Test collection without ingesting. |
| GET | `/api/cost/kubernetes` | devops | Kubernetes cost bindings. |
| GET/POST | `/api/cost/kubernetes/clusters` | devops (POST = Cost operate) | List bindings or bind a Kubernetes connection to a cost connection. |
| GET | `/api/cost/kubernetes/clusters/:id` | devops | One cluster binding. |
| GET/POST | `/api/cost/kubernetes/clusters/:id/snapshots` | devops (POST = Cost operate) | List or upload collector snapshots. |
| GET | `/api/cost/kubernetes/clusters/:id/workloads` | devops | Workload allocation. `/allocations` returns the same view. |
| GET | `/api/cost/kubernetes/clusters/:id/optimization` | devops | Kubernetes optimization findings. |
| GET | `/api/cost/kubernetes/clusters/:id/reconciliation` | devops | Compare allocated Kubernetes cost with the cloud bill. |
| GET | `/api/cost/kubernetes/clusters/:id/collection-health` | devops | Collector health. |
| POST | `/api/cost/kubernetes/clusters/:id/validate` | devops | Readiness check. Does not install OpenCost or edit workloads. |
| POST | `/api/cost/kubernetes/clusters/:id/sync` | devops | Accepted request. Data arrives by snapshot upload or the private collector. |
| POST | `/api/cost/kubernetes/clusters/:id/fixture` | Cost operate | Issue a least-privilege collector token, shown once. |
| POST | `/api/cost/kubernetes/clusters/:id/restart`, `/scale`, `/resume`, `/drain`, `/delete` | devops | Always refused with 403. The cost worker cannot edit workloads. |
| POST | `/api/cost/collector/snapshots` | collector bearer token | Private collector uploads a snapshot. |
| GET | `/api/cost/ai-proof` | devops | Latest 20 redaction proofs for the signed-in user’s cost-related `POST /api/copilot` requests. Returns `safe`, `blocked`, `dropped_key_count`, and `proofs[]`. Proofs store counts only. |

The Cost analysis assistant itself calls `POST /api/copilot`. See [FEATURES.md](./FEATURES.md#cost-analysis-and-the-ai-assistant) and [AI_ASSISTANT.md](./AI_ASSISTANT.md).

---

## App checks, savings, builds and workflows

All routes need a DevOps sign-in and show only projects that the person may see. How people use them is in [HOW_TO_USE.md](./HOW_TO_USE.md).

| Method | Path | What it does |
| --- | --- | --- |
| GET, POST | `/api/devops/checks` | List checks. Start one. |
| GET | `/api/devops/checks/options` | What can be checked. |
| GET | `/api/devops/checks/:id`, `/:id/report` | One check, and its report. |
| POST | `/api/devops/checks/:id/stop` | Stop within ten seconds. |
| GET, PUT | `/api/devops/checks/problems`, `/problems/:id` | Problems in order, and one problem. |
| POST | `/api/devops/checks/problems/:id/explain`, `/feedback`, `/check-again` | AI text, rating, and a new check. |
| any | `/api/devops/checks/schedules`, `/api/devops/checks/repositories/:id/…` | Repeated checks, and pull request checks of a repository. |
| GET, POST | `/api/devops/check-targets` | Sites. |
| GET, PUT, DELETE | `/api/devops/check-targets/:id` | One site and its limits. |
| POST | `/api/devops/check-targets/:id/prove`, `/approvals` | Proof of ownership, and approval for production. |
| GET, POST, PUT, DELETE | `/api/devops/secrets`, `/:id` | Saved keys. A value is never returned. |
| GET, POST | `/api/devops/github-app`, `/finish` | Connected repositories. |
| GET, PUT | `/api/devops/ai/settings` | Where AI may be used, and the uses. Managers change it. |
| GET | `/api/cost/cut` | The bill, the savings and the accounts. |
| POST | `/api/cost/cut/read`, `/ask`, `/savings/:id` | Read now, ask about the bill, and decide on a saving. |
| GET | `/api/devops/builds`, `/:repo` | Repositories, and the builds of one. |
| POST | `/api/devops/builds/:repo/runs/:run` | A manager runs the failed jobs again. |
| GET, POST | `/api/devops/terraform-compare` | The AWS accounts, and compare one with a list of Terraform resources. |
| GET, POST | `/api/devops/evidence/controls` | Audit facts, and draft answers to questions. Managers who see every project. |
| GET, POST | `/api/devops/builds/:repo/start` | The builds that a person can start, and start one. One that may release needs `change`, the number of an approved change. |
| GET | `/api/devops/builds/:repo/runs/:run` | Why a build failed. `?ai=true` asks the model. |
| GET | `/api/devops/builds/:repo/release/:number` | The risk of a pull request. |
| GET | `/api/devops/incidents/:id/why` | Up to three possible causes. `?ai=true` asks the model. |
| GET, POST | `/api/devops/flows` | Workflows. Managers save them. |
| POST | `/api/devops/flows/test`, `/runbook` | Test on past events, and ask to run a runbook. |
| DELETE | `/api/devops/flows/:id` | Delete a workflow. |
| POST | `/api/devops/flows/runs/:id/approve`, `/refuse`, `/step`, `/undo` | Decide on a run, finish a runbook step, take a step back. |
| GET, POST | `/api/devops/service-map` | The map, and match a resource to a service. |
| GET | `/api/devops/incidents/:id/alerts` | The alerts that joined an incident, and the one that most likely started it. |
| POST | `/api/devops/incidents/:id/alerts/:alert/move-out` | Give one alert its own incident. |
| PUT | `/api/devops/alert-groups` | How many minutes apart alerts may join: `project_id`, `minutes` (0 to 60, 0 is off). |
| GET, POST | `/api/devops/incidents/:id/runbook-draft` | A runbook draft from a finished incident, and save it or throw it away. |
| GET | `/api/devops/iam/approvals/:id/advice` | Facts, a suggestion and a reply. `?ai=true` asks the model to word the reply. |
| POST | `/api/devops/iam/approvals/:id/question`, `/api/devops/iam/access-requests/:id/answer` | Ask the person, and answer: `text`. |
| GET | `/api/devops/k8s-failures/failures/:id/fix` | Why a container stopped, and one small change that may help. |
| GET | `/api/devops/code-changes` | Repositories, and the pull requests that were opened. Filter with `source` and `source_id`. |
| PUT | `/api/devops/code-changes/repositories` | Allow pull requests for a repository: `repo_id`, `on`. |
| POST | `/api/devops/code-changes/preview`, `/api/devops/code-changes/open` | Show the exact lines, and open a draft pull request with the `check` of the preview. |
| POST | `/api/devops/code-changes/terraform` | Both ways to end a Terraform difference, or the import text. |
| POST | `/api/devops/code-changes/choice` | Count a choice that happens in the browser. |
| GET | `/api/devops/helper-counts` | What people did with the suggestions in 90 days. |
| POST | `/api/devops/service-map/restore-tests` | Write down a restore test: `resource_id`, `tested_on`, `worked`, `minutes`. |
| POST | `/api/devops/log-address` | Where the logs of a project open: `project_id`, `address`. An empty address removes it. |
| POST | `/api/devops/checks/problems/:id/draft-test` | A test for a code problem, written by the model and not run. |
| GET | `/api/devops/role-home` | Numbers and next steps for a role. |

---

## Example: record a Change Request from GitHub Actions

See [CICD.md](./CICD.md) for the full **single POST** and **two-phase** (`implementing` → `implemented`) samples, including `summary` from the PR body. Do **not** send a hardcoded `environment: dev` unless you must pin env. The same snippets are on DevOps **Changes** (webhook panel).

---

## Route count (registered in `main.go`)

About **381** `HandleFunc` paths. Sub-routes (`/approve`, `/close`, `/cab-approve`, `/members`, …) are extra methods on those prefixes and are listed in the tables above.
