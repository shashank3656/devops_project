# Troubleshooting

## Frontend cannot connect to backend

Check:

- backend is running
- `NEXT_PUBLIC_API_URL` points to a browser-reachable URL
- ingress or port exposure is correct

Useful checks:

```bash
curl -s http://localhost:8080/health
kubectl get ing -n infragate
```

## Helm renders but app does not work

Common causes:

- wrong ingress hostnames
- missing backend secrets
- wrong database or Redis endpoints
- frontend API URL does not match backend ingress host

Use:

```bash
helm template infragate ./helm/infragate
kubectl describe deploy -n infragate
kubectl logs deploy/<name> -n infragate
```

## Frontend build issues

Run the failing portal directly:

```bash
make frontend-build
make admin-build
make devops-build
```

With strict Next.js builds, fix the first reported TypeScript or JSX error, then rerun.

## Invalid token / 401 issues

Check:

- backend and frontend are pointing to the same API environment
- session and auth secrets are stable
- the browser is not using an old token from another deployment

## Notifications are not being delivered

Check:

- SMTP settings
- Slack / Teams / webhook URLs
- **Webhooks, Outgoing webhooks, Send a test**, which says why a call failed
- **Retries**, for messages that failed three times
- backend logs for delivery errors

An address inside your network is refused unless its host is in `WEBHOOK_ALLOWED_INTERNAL_HOSTS`.

## A webhook answers 401

- The secret is not set on the API. GitHub, pipeline, Slack and Teams calls are refused until it is ([CONFIGURATION.md](./CONFIGURATION.md)).
- The webhook does not have the right use, for example **Outside status** for AWS and Azure health events.
- `SESSION_SECRET` was changed, so saved webhook secrets cannot be read. Create the webhook again.

## Database or Redis startup failures

Check:

- `DATABASE_URL` or `DB_*` settings
- `REDIS_ADDR` and `REDIS_PASSWORD`
- network reachability from the backend pod/container

## Kubernetes connection test fails (DevOps)

| Symptom | Likely cause | Fix |
| --- | --- | --- |
| `cluster endpoint must use https` | HTTP or invalid URL | Use the cloud control plane HTTPS URL from EKS/AKS/GKE. |
| `cannot target private or loopback` | Minikube / kind URL | Use a reachable endpoint, `in_cluster` mode, or set `K8S_SKIP_ENDPOINT_PROBE=true` locally only. |
| `secret_ref … is not configured` | Missing server env | Set `K8S_SECRET_REF_<REF>` or `K8S_SECRET_REFS` on the API host ([CONFIGURATION.md](./CONFIGURATION.md)). |
| `could not reach cluster endpoint` | Network / firewall | Ensure the API host can reach the cluster API (443). For dev without reachability, use `K8S_SKIP_ENDPOINT_PROBE=true`. |
| Test passes but workspace empty | Synthetic vs live data | Dashboard data may be seeded/demo until live K8s API integration is enabled for that environment. |

## Connectivity Investigator (CLOUD-NET-01)

| Symptom | Likely cause | Fix |
| --- | --- | --- |
| `External destinations are disabled until allowlisted` | Default closed policy | Allowlist the hostname under **Probe agents**, or set `CONNECTIVITY_ALLOW_EXTERNAL=true` for an approved env. |
| Preview OK but run returns 503 | Kill-switch | Unset `CONNECTIVITY_DISABLE_NEW_RUNS`. |
| Run stays running / times out | Agent not polling | Start `workers/connectivity-agent` with `CONNECTIVITY_AGENT_TOKEN` and wait for a healthy heartbeat. |
| Live run is Inconclusive with offline agent | By design | Offline/unavailable agents never fall through to an API-host probe that could look like destination failure. |
| Fixture agent cannot start a live run | By design | Seed fixtures are labelled and blocked from genuine diagnostics. |
| Verdict **Inconclusive** after agent outage | By design | Agent disconnect is never treated as Blocked. |
| Static analysis “Unsupported” on TCP/TLS | By design | AWS Reachability Analyzer-style path is configuration-only; use a live agent for TCP/TLS. |
| 429 on start run | Destination rate limit | Wait for `Retry-After`, or raise `CONNECTIVITY_RATE_MAX` / window for non-prod only. |
| Paid provider analysis 403 | Missing approval | Re-preview, check charge warning, send `X-Connectivity-Approve: 1`. |
| Fixtures seed forbidden | Production runtime | Fixtures are hard-disabled when `APP_ENV=production`. |

## Resource Cleanup Lifecycle (CLOUD-RCL-01)

| Symptom | Likely cause | Fix |
| --- | --- | --- |
| Empty state “Connect a cloud account” | No NF-01 accounts for the project | Onboard under **Cloud accounts**, then reopen Cleanup. |
| Manual run rejected: select account/region | Incomplete wizard | Select at least one onboarded account and one region. |
| Run status `partial` / skipped accounts | Account disabled, wrong project, or empty inventory | Fix account status/onboarding; incomplete inventory is recorded — never treated as “resource absent”. |
| No candidates after scan | Rules did not match inventory | Confirm inventory has unattached volumes / unassociated addresses in the selected regions, or seed non-prod fixtures. |
| Execute button disabled / 409 on execute | Flags off or plan not approved | Set `CLEANUP_EXECUTION_ENABLED=true`, approve plan, type `DELETE`. Live cloud delete also needs `CLEANUP_EXECUTION_MODE=live` + `CLEANUP_LIVE_DELETE=true`. |
| Owner cannot approve own plan | Separate-approver policy | Default on. Set `CLEANUP_REQUIRE_SEPARATE_APPROVER=false` only for drills. |
| Execution blocked on unknown IaC/activity | Safety gate | Confirm `iac_unmanaged` + `activity_reviewed` on retire/plan create. |
| Partial plan after first failure | By design | Batch stops remaining resources after the first failed/unknown attempt. |
| Fixtures seed forbidden | Production runtime | Set `ALLOW_CLEANUP_FIXTURES` only in non-prod; blocked when `APP_ENV=production`. |
