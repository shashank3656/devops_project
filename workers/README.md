# Workers

Outbound agents and connectors. Shared helpers stay at the root; each product worker lives in its own folder.

```
workers/
  common.py                         # shared helpers
  private_outbound_connector.py     # monitoring push connector
  push_monitoring_sample.py
  vuln_agent.py
  .env / .env.example
  connectivity-agent/               # CLOUD-NET-01 probe agent
    Dockerfile
    README.md
    connectivity_probe_agent.py
  kfr-collector/                    # SRE-FR-01 failure recorder collector
    Dockerfile
    requirements.txt
    kfr_collector.py
    README.md
```

Helm charts for these agents live under `helm/<name>/` (for example `helm/connectivity-agent/`, `helm/kfr-collector/`).

## Build images

Always use `workers/` as the Docker build context:

```bash
cd workers
docker build -f connectivity-agent/Dockerfile -t ghcr.io/opstrellis/connectivity-agent:1.0.0 .
docker build -f kfr-collector/Dockerfile -t ghcr.io/opstrellis/kfr-collector:1.0.0 .
```

## CI/CD (manual)

GitHub Actions workflow [`.github/workflows/publish-workers.yaml`](../.github/workflows/publish-workers.yaml) is **manual only** (`workflow_dispatch`).

1. Open **Actions → Publish Workers → Run workflow**
2. Choose `connectivity-agent`, `kfr-collector`, or `all`
3. Optionally set an image tag, push `:latest`, and/or Helm deploy

Publish-only needs `packages: write` (uses `GITHUB_TOKEN`). Helm deploy additionally needs secrets `KUBECONFIG` (base64), plus `CONNECTIVITY_AGENT_TOKEN` and/or `KFR_COLLECTOR_TOKEN`. See [docs/CICD.md](../docs/CICD.md#publish-workers-manual).
