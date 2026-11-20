# CLOUD-NET-01 — Cloud Connectivity Investigator

Help operators locate the evidenced boundary where an authorised connection fails.

## Phases delivered

| Phase | Scope | Status |
| --- | --- | --- |
| 1 | Registered-agent DNS/TCP/TLS plus read-only results | Implemented |
| 2 | AWS static adapter (capability manifest); Azure/GCP gated behind env flags | Implemented as capability gating + labelled static scaffold. Live Reachability Analyzer / Connectivity Test API calls are not wired yet — routing stays Not checked. |
| 3 | Comparisons and incident evidence links | Implemented |

## Navigation

Infrastructure → **Connectivity** (`/connectivity`)

Wizard order: **Scope → Method (live/static) → Source and destination → Review**. Live mode requires a registered agent; static mode uses an enabled provider adapter only.

## API (BRD)

| Method | Path | Purpose |
| --- | --- | --- |
| POST | `/api/connectivity/previews` | Preview plan (source, destination, protocol, port, mode) |
| POST | `/api/connectivity/runs` | Start run from `preview_id` + `plan_hash` (202) |
| GET | `/api/connectivity/runs/{id}` | Phase results |
| POST | `/api/connectivity/runs/{id}/cancel` | Cancel (preserves completed evidence) |

Also: agents, endpoints/allowlist, capabilities, compare, incident-link, create-incident, save-pair, agent job poll/result. Aliased under `/api/devops/connectivity/*`.

## Safety

- No arbitrary port scanning, packet capture, HTTP body, or login.
- Metadata / link-local / loopback blocked via shared `ipIsPublicForProbe` SSRF guard; private destinations need allowlist.
- External destinations disabled until allowlisted (or `CONNECTIVITY_ALLOW_EXTERNAL=true`).
- Agent has no inbound listener; pulls expiring signed jobs over TLS 443.
- Static provider analysis is labelled separately from live probes and never claims a packet test.
- Agent disconnect / timeout → **Inconclusive**, not Blocked.
- Paid provider analysis requires preview + `X-Connectivity-Approve: 1`.
- Per-destination rate limit (default 5 runs / 60s); completed report retention default 90 days (`CONNECTIVITY_RETAIN_DAYS`).
- Max 3 probes per run; connect timeout 5s; overall agent job 60s.
- Rollback kill-switch: `CONNECTIVITY_DISABLE_NEW_RUNS=true` blocks new runs without changing networks.

## Agent

```bash
export OPSTRELLIS_API_URL=https://api.example
export CONNECTIVITY_AGENT_TOKEN=cnet_…
python3 workers/connectivity-agent/connectivity_probe_agent.py --poll
```

Docker / Helm:

```bash
cd workers && docker build -f connectivity-agent/Dockerfile -t ghcr.io/opstrellis/connectivity-agent:1.0.0 .
helm upgrade --install cnet-agent ./helm/connectivity-agent \
  --set apiUrl=https://api.example \
  --set agentToken=cnet_…
```

CI (manual only): **Actions → Publish Workers** — choose `connectivity-agent`. See [CICD.md](./CICD.md#publish-workers-manual).

Non-production optional: `CONNECTIVITY_LOCAL_PROBE=true` may run a bounded DNS/TCP/TLS probe on the API host **only when a healthy agent is selected**. Offline or never-seen agents finalise **Inconclusive** — they never fall through to a local probe that could look like destination failure. Seed fixtures are labelled `[FIXTURE]`, stay unavailable, and cannot run live diagnostics.

## Provider flags

- `CONNECTIVITY_AWS_ENABLED=true` — enable AWS Reachability Analyzer static adapter path
- `CONNECTIVITY_AZURE_ENABLED=true` — enable after individual capability tests
- `CONNECTIVITY_GCP_ENABLED=true` — enable after individual capability tests

## Acceptance coverage (tests)

`backend/test/connectivity_test.go` covers blocked targets, plan hash, capability gaps, static labelling, NXDOMAIN, hostname validation, and access denials.