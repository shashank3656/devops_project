# Kubernetes Failure Recorder collector (SRE-FR-01)

Outbound-only cluster collector. No inbound listener.

## Run locally

```bash
pip install -r workers/kfr-collector/requirements.txt
export OPSTRELLIS_API_URL=https://your-opstrellis
export OPSTRELLIS_COLLECTOR_TOKEN=ost_kfr_…
export OPSTRELLIS_COLLECTOR_ID=1
python3 workers/kfr-collector/kfr_collector.py --once
```

## Build image

```bash
cd workers
docker build -f kfr-collector/Dockerfile -t ghcr.io/opstrellis/kfr-collector:1.0.0 .
```

## Helm

See `helm/kfr-collector/`.

## CI/CD

Manual publish: **Actions → Publish Workers** (choose `kfr-collector`). See `docs/CICD.md`.
