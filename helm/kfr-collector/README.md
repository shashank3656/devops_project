# Kubernetes Failure Recorder collector

Outbound-only collector for OpsTrellis SRE-FR-01.

## Install

1. In OpsTrellis: **Operations → Kubernetes failures → Connect cluster**
2. Copy the one-time collector token
3. Download install YAML from the UI (**Install YAML**) or `GET /api/devops/k8s-failures/collectors/{id}/install`
4. Replace `REPLACE_WITH_COLLECTOR_TOKEN` and apply, **or** use Helm:

```bash
# Build/push image (optional if using published tag)
cd workers
docker build -f kfr-collector/Dockerfile -t ghcr.io/opstrellis/kfr-collector:1.0.0 .
docker push ghcr.io/opstrellis/kfr-collector:1.0.0

helm upgrade --install kfr ./helm/kfr-collector \
  --set apiUrl=https://your-opstrellis \
  --set collectorId=1 \
  --set collectorToken=ost_kfr_... \
  --set namespaces=payments,checkout \
  --set captureLogs=true
```

Or run the Python agent from a jump host with kubeconfig:

```bash
pip install -r workers/kfr-collector/requirements.txt
export OPSTRELLIS_API_URL=https://your-opstrellis
export OPSTRELLIS_COLLECTOR_TOKEN=ost_kfr_...
export OPSTRELLIS_COLLECTOR_ID=1
export OPSTRELLIS_NAMESPACES=payments,checkout
export OPSTRELLIS_CAPTURE_LOGS=true
python3 workers/kfr-collector/kfr_collector.py --once
```

## CI/CD

Manual image publish (and optional Helm): **Actions → Publish Workers** (`publish-workers.yaml`). See `docs/CICD.md`.

## Permissions

- Required: get/list/watch pods, events, and workload controllers
- Optional: pods/log (bounded previous-container snippets)
- Denied by default: secrets, exec, attach, node filesystem

## Notes

- Capture complete ≠ healthy
- Watch reconnects record coverage gaps
- Spool drops are recorded instead of filling the node
