# OpsTrellis Cloud Connectivity Investigator probe agent
# Build from workers/: docker build -f connectivity-agent/Dockerfile -t ghcr.io/opstrellis/connectivity-agent:1.0.0 .
FROM python:3.12-slim

WORKDIR /app
COPY connectivity-agent/connectivity_probe_agent.py /app/connectivity_probe_agent.py

ENV PYTHONUNBUFFERED=1
USER nobody
ENTRYPOINT ["python3", "/app/connectivity_probe_agent.py"]
CMD ["--poll"]
