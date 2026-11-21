# Connectivity probe agent

Outbound-only agent for OpsTrellis CLOUD-NET-01.

## Install

1. In OpsTrellis: **Infrastructure → Connectivity → Probe agents**
2. Register an agent for a concrete project/environment and copy the one-time token
3. Allowlist destinations that should be probeable
4. Run the agent:

```bash
cd workers
docker build -f connectivity-agent/Dockerfile -t ghcr.io/opstrellis/connectivity-agent:1.0.0 .
docker push ghcr.io/opstrellis/connectivity-agent:1.0.0

helm upgrade --install cnet-agent ./helm/connectivity-agent \
  --set apiUrl=https://your-opstrellis \
  --set agentToken=cnet_...
```

Or from a jump host:

```bash
export OPSTRELLIS_API_URL=https://your-opstrellis
export CONNECTIVITY_AGENT_TOKEN=cnet_...
python3 workers/connectivity-agent/connectivity_probe_agent.py --poll
```

## Permissions / bounds

- Fetches expiring signed jobs over TLS 443 only (no inbound listener)
- DNS lookup, TCP connect, TLS handshake with validation
- No HTTP body, login, packet capture, or port scanning
- Rejects localhost, metadata, and DNS-rebinding targets

## CI/CD

Manual image publish (and optional Helm): **Actions → Publish Workers** (`publish-workers.yaml`). See `docs/CICD.md`.

## Notes

- A successful probe proves only the tested source, destination, protocol, and time
- Agent disconnect yields Inconclusive, not Blocked
- Static provider analysis is separate from live probe evidence
