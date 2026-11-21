# OpsTrellis Kubernetes Failure Recorder collector
# Build from workers/: docker build -f kfr-collector/Dockerfile -t ghcr.io/opstrellis/kfr-collector:1.0.0 .
FROM python:3.12-slim

WORKDIR /app
COPY kfr-collector/requirements.txt /app/requirements.txt
RUN pip install --no-cache-dir -r /app/requirements.txt

COPY kfr-collector/kfr_collector.py /app/kfr_collector.py
COPY common.py /app/common.py

ENV PYTHONUNBUFFERED=1
USER nobody
ENTRYPOINT ["python3", "/app/kfr_collector.py"]
CMD []
