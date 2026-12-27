# RBAC endpoint inventory (BRD-06)

Companion to [RBAC_MATRIX.md](./RBAC_MATRIX.md). Lists high-risk routes and the guard applied. UI nav hiding is **not** authorization; these checks are authoritative.

## DevOps manager-only (`requireDevopsManager` → 403)

| Method | Path | Notes |
| --- | --- | --- |
| GET | `/api/devops/users` | DevOps user directory |
| GET | `/api/devops/workload` | Workload summaries |
| POST | `/api/devops/requests/:id/approve` | PR approve (also gated by runbook / high-risk ack) |
| POST | `/api/devops/requests/:id/reject` | PR reject |
| POST | `/api/devops/requests/:id/promote` | Environment promote |
| GET/POST | `/api/devops/access-overrides` | Time-boxed access |
| DELETE | `/api/devops/access-overrides/:id` | Revoke override |
| POST | `/api/devops/environment-drift/fix` | Apply drift fix |
| POST | `/api/devops/changes/:id/rollout` | Progressive rollout stages |
| POST | `/api/devops/policies` | Rego policy writes |
| GET/PATCH | `/api/devops/notification-settings` | Ops notification routing |
| GET/PATCH | `/api/devops/assistant` | Assistant off switch, limit, use and ratings |
| POST | `/api/devops/retry-center/:id` | Retry failed delivery |
| GET/POST/PATCH/DELETE | `/api/devops/outbound-webhooks`, `/:id`, `/:id/test` | Outgoing webhooks |
| POST | `/api/devops/expiry-tracker/actions` | Credential expiry actions |
| POST | `/api/devops/cloud/accounts` | Cloud account onboard (manager **and** member of target devops team) |
| PATCH | `/api/devops/cloud/accounts/:id` | Disable, metadata, or trust rotation (same team manager) |
| POST | `/api/devops/cloud/accounts/:id/test` | Connection test (same team manager) |
| POST | `/api/devops/promotions/:id/promote` | Environment promote (manager; freeze + gates enforced server-side) |
| POST | `/api/devops/rollback-console` | Prepare rollback draft (manager) |

Additional manager gates exist on deployment gate approvals, project lifecycle writes, and deploy-intelligence branch protection — see `requireDevopsManager` in the backend tree.

## Kubernetes project access

Group and project levels are saved by an admin at `GET/PUT /api/admin/teams/:id/k8s-access`. Effective access is the lower of the two, then the higher result across the person’s groups. Admin can read and write every project.

| Method | Path | Notes |
| --- | --- | --- |
| GET | `/api/devops/k8s-clusters` and the other Kubernetes reads | Read on that project. A list with no project returns only readable projects. |
| POST | `/api/devops/k8s-connections` | Write on that project. |
| POST | `/api/devops/k8s-connections/test` | Write on that project. |
| POST | `/api/devops/k8s-workload-actions` | Write on that project. Env freeze → **409**. Sends nothing: it answers with the `kubectl` command. |
| POST/GET | `/api/devops/k8s-terminal-launch`, `k8s-terminal-session`, `k8s-terminal-attach`, `k8s-terminal-command` | Always **501**: there is no terminal. |

## Connectivity investigator (CLOUD-NET-01)

Infrastructure section page `connectivity`. Project access uses `catalogEnvironmentsAllowed` (same pattern as Kubernetes failures). Agents authenticate with `X-Connectivity-Agent-Token`, not portal grants.

### Cleanup (CLOUD-RCL-01)

Infrastructure section page `cleanup`. Project access uses `catalogEnvironmentsAllowed`. **GET** is read for any DevOps user with project access (including viewers). **POST** mutations require project **write** (`authzWrite`); viewers receive 403. Live execution is gated by configuration (off by default; simulation/live require operator enablement after recovery drills).

| Method | Path | Notes |
| --- | --- | --- |
| GET | `/api/cleanup/*` and `/api/devops/cleanup/*` | `requireDevopsUser` + project read access |
| POST | `/api/cleanup/*` mutations (runs, decisions, plans, schedules, seed) | `requireDevopsUser` + project **write** (viewers blocked) |
| GET/POST | `/api/cleanup/runs`, `/api/cleanup/accounts` | Manual account-scoped discovery (POST = write) |
| POST | `/api/cleanup/candidates/bulk-decision` | Bulk assign / investigate only |
| POST | `/api/cleanup/plans/:id/approve` | Separate approver (default) + write |
| POST | `/api/cleanup/plans/:id/cancel` | Cancel before execute |
| POST | `/api/cleanup/plans/:id/execute` | Requires `CLEANUP_EXECUTION_ENABLED` (+ live flags for cloud delete) |
| POST | `/api/cleanup/plans/:id/verify-savings` | After live provider-verified completion |
| GET/POST | `/api/cleanup/schedules` | Optional scheduled discovery (POST = write) |

| Method | Path | Guard |
| --- | --- | --- |
| GET/POST | `/api/connectivity/*` and `/api/devops/connectivity/*` | `requireDevopsUser` + project access |
| POST | `/api/connectivity/runs` | Preview + plan hash; paid provider needs `X-Connectivity-Approve: 1` |
| POST | `/api/connectivity/agent/heartbeat`, `.../agent/jobs`, `.../agent/jobs/:id/result` | Agent token only (section gate skipped) |

## Cost analysis

`/api/cost/*` requires a DevOps user. Results are limited to projects the user can see. Team cost access on a project is **view** or **operate**. Admins can see all cost data.

| Method | Path | Guard |
| --- | --- | --- |
| GET | `/api/cost/overview`, `/tree`, `/projects`, `/explorer`, `/export`, `/anomalies`, `/recommendations`, `/savings`, `/calculations/:id`, `/configuration`, `/kubernetes`, `/ai-proof` | DevOps user; Cost view on visible projects |
| POST | `/api/cost/allocation-rules`, `/api/cost/budgets`, `/api/cost/connections`, `/api/cost/connections/:id/import`, `/fixture`, `/test` | Cost operate |
| DELETE | `/api/cost/allocation-rules/:id`, `/api/cost/budgets/:id` | Cost operate |
| POST | `/api/cost/recommendations/:calc_id` | Cost operate on the recommendation’s project. Records a review decision and does not execute a change. |
| POST | `/api/cost/kubernetes/clusters`, cluster snapshot upload, and cluster fixture | Cost operate |
| POST | `/api/cost/collector/snapshots` | Collector bearer token for that cluster binding |
| POST | `/api/copilot` | Signed-in user. Every record is checked against that user's own access, including the open one and earlier ones. |
| POST | `/api/requests/describe` | Signed-in user; only their own projects and resources |
| POST | `/api/copilot/brief` | Signed-in user who can open the incident or request |
| POST | `/api/copilot/feedback` | The person who asked the question |
| GET/PUT/PATCH | `/api/admin/teams/:id/cost-access` | Admin. Reads or saves each project’s Cost access for a team as `view` or `operate`. |

## DevOps user (`requireDevopsUser` → 401/403)

Any authenticated DevOps user (or admin acting in DevOps) may call read-heavy DevOps APIs: tickets list, incidents, changes, scorecards, **cloud inventory** list/detail (scoped to **member devops teams**; **read-only**, no cloud mutate routes), **cloud account** catalog/detail (scoped to **member devops teams**; no secrets in JSON), health, etc. Mutations that change production state still require manager where noted above.

| GET | `/api/devops/cloud/resources` | devops member teams | Read-only inventory |
| GET | `/api/devops/cloud/resources/:id` | devops member teams | Read-only row |
| GET | `/api/devops/cloud/accounts` | devops member teams | Catalog (no credentials) |
| GET | `/api/devops/cloud/accounts/:id` | devops member teams | Detail (no credentials) |
| GET | `/api/devops/k8s-connections` | devops user | Projects, connections, auth modes (`has_auth_credential` only) |
| GET | `/api/devops/operator-activity` | devops user | Operator audit trail; filtered to visible projects (optional `project_id`, `environment`, `resource_type` + `resource_id`) |
| GET | `/api/devops/guarded-action-context` | devops user | NF-05 pre-flight (permissions, freeze, incidents, SHA); does not mutate |
| GET | `/api/devops/resource-context` | devops user / manager | NF-07 read-only context panel (`kind` + `id`); ticket/change require manager; no mutate |
| GET | `/api/devops/environment-catalog` | devops user | NF-03 environment catalog for visible projects |
| PATCH | `/api/devops/environment-catalog` | manager | NF-03 catalog metadata (type, region, cluster override, owners, cloud account link) |
| GET | `/api/admin/cloud/accounts` | admin | All onboarded accounts (read-only) |

Cloud account and inventory routes live in the one portal under DevOps/operations grants. Admins do not onboard accounts in a separate UI (DevOps managers only).

## Current operational flows

These checks are the ones the live screens use. Detail is in [FLOWS.md](./FLOWS.md).

| Method | Path | Guard |
| --- | --- | --- |
| POST | `/api/maintenance/windows` | Signed-in user. Falls back to a DevOps manager or admin when the creator has no manager. |
| POST | `/api/maintenance/windows/:id/decision` | Current step: creator’s manager, then DevOps manager **or admin**, then admin. The creator is always denied. |
| POST | `/api/devops/iam/approvals/:id/decision` | DevOps approver (admin or `devops_user`). The requester is denied. |
| POST | `/api/webhooks/iam-access` | `IAM_ACCESS_CALLBACK_SECRET`. This is what records the grant. |
| POST | `/api/oncall/roster` | Admin, DevOps manager, or a person who can manage that team. Body may include `timezone`. |
| POST | `/api/oncall/covers/decision` | The person who was asked to cover. |

## Portal read scopes

| Method | Path | Guard |
| --- | --- | --- |
| GET | `/api/me/changes` | Visible projects only; **POST denied** |
| GET | `/api/me/incidents` | Team + project visibility |
| GET | `/api/me/scorecards` | Visible services |

## Checks, savings and workflows

| Path | Who |
| --- | --- |
| `/api/devops/checks*`, `/api/devops/check-targets*` | DevOps user, only projects that the person may see. An active test on production needs two other managers |
| `/api/devops/secrets*`, `/api/devops/ai/settings` (change) | Managers |
| `/api/cost/cut*` | Cost access. A saving is never approved by the person who asked |
| `POST /api/devops/builds/:repo/runs/:run`, `POST /api/devops/builds/:repo/start`, `POST /api/devops/service-map/restore-tests`, `POST /api/devops/log-address` | DevOps manager, only projects that the person may see |
| `/api/devops/evidence/controls` | DevOps manager who sees every project |
| `PUT /api/devops/alert-groups`, `/api/devops/incidents/:id/runbook-draft`, `PUT /api/devops/code-changes/repositories`, `/api/devops/helper-counts` | DevOps manager, only projects that the person may see |
| `POST /api/devops/code-changes/preview`, `POST /api/devops/code-changes/open` | DevOps user who may change the project, only for a repository that a manager turned on |
| `/api/devops/iam/approvals/:id/advice`, `/api/devops/iam/approvals/:id/question` | A person who decides about access, never for their own request |
| `POST /api/devops/iam/access-requests/:id/answer` | The person who made the request |
| `POST /api/devops/incidents/:id/alerts/:alert/move-out` | DevOps user who may change the incident |
| `GET /api/devops/code-changes`, `POST /api/devops/code-changes/terraform`, `/api/devops/k8s-failures/failures/:id/fix`, `GET /api/devops/incidents/:id/alerts` | DevOps user, only projects that the person may see |
| `/api/devops/builds*`, `/api/devops/service-map`, `/api/devops/terraform-compare`, `/api/devops/incidents/:id/why` | DevOps user, only projects that the person may see |
| `/api/devops/flows*` | DevOps user reads and asks. Managers save, approve and refuse, never their own request. A step without approval is refused and recorded |

## Admin / break-glass

| Method | Path | Guard |
| --- | --- | --- |
| `/api/admin/*` | Bearer admin JWT via `requireAdmin` |
| Break-glass | `X-Admin-Secret` | Off in production. Rejected when `Origin` header present (browser), or without a fresh one-time code |

## URL bypass audit (sample)

| Hidden in UI | API still protected? |
| --- | --- |
| DevOps contributor opens `/approval-center` | Approve POST returns **403** without `is_manager` |
| User opens DevOps URL | **403** without `devops_user` |
| User POST create CHG | **405/403** — catalog is GET-only |
| Admin break-glass from browser | **Rejected** — no Origin allowed |

## Automated tests

- `TestAdminBreakGlassRejectsBrowserOrigin` — break-glass cannot be used from a browser Origin.
- `TestDevopsUsersHandlerRequiresAuth` — manager route rejects missing Bearer token.
- `TestDevopsGuardedActionContextRequiresAuth` — guarded pre-flight rejects missing Bearer token.
- `TestDevopsEnvironmentCatalogRequiresAuth` — environment catalog rejects missing Bearer token.
- `TestDevopsK8sWorkloadActionsRequiresAuth` — K8s day-2 actions reject missing Bearer token.
