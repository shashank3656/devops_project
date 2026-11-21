# Connectivity probe agent (CLOUD-NET-01)

Outbound-only DNS/TCP/TLS probe agent. No inbound listener.

## Run locally

```bash
export OPSTRELLIS_API_URL=https://your-opstrellis
export CONNECTIVITY_AGENT_TOKEN=cnet_…
python3 workers/connectivity-agent/connectivity_probe_agent.py --poll
```

## Build image

```bash
cd workers
docker build -f connectivity-agent/Dockerfile -t ghcr.io/opstrellis/connectivity-agent:1.0.0 .
```

## Helm

See `helm/connectivity-agent/`.

## CI/CD

Manual publish: **Actions → Publish Workers** (choose `connectivity-agent`). See `docs/CICD.md`.
