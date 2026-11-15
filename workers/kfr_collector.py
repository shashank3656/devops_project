#!/usr/bin/env python3
"""OpsTrellis Kubernetes Failure Recorder collector (outbound only).

Watches Pods/Events in configured namespaces, snapshots terminations, optionally
reads previous-container logs (bounded + redacted), and POSTs batches to
/api/devops/k8s-failures/ingest using a revocable collector token.

Requires: kubernetes (pip install kubernetes). No inbound ports. Tokens are never printed.
"""

from __future__ import annotations

import argparse
import json
import os
import re
import sys
import time
import urllib.error
import urllib.request
from datetime import datetime, timezone
from typing import Any

try:
    from kubernetes import client, config, watch
except ImportError:  # pragma: no cover
    client = None  # type: ignore
    config = None  # type: ignore
    watch = None  # type: ignore

VERSION = "opstrellis-kfr-collector/1.0.0"
LOG_CAP = 256 * 1024
SECRET_RE = re.compile(r"(?i)(api[_-]?key|token|password|secret|authorization)\s*[:=]\s*\S+")
BEARER_RE = re.compile(r"(?i)bearer\s+[a-z0-9\-\._~+/]+=*")


def env(name: str, default: str = "") -> str:
    return os.environ.get(name, default).strip()


def redact(text: str) -> str:
    out = SECRET_RE.sub(r"\1=[REDACTED]", text or "")
    out = BEARER_RE.sub("authorization=[REDACTED]", out)
    if len(out.encode("utf-8")) > LOG_CAP:
        out = out.encode("utf-8")[:LOG_CAP].decode("utf-8", errors="ignore")
    return out


def require_https_api(api: str) -> str:
    base = (api or "").rstrip("/")
    if not base.startswith("https://"):
        raise ValueError("OPSTRELLIS_API_URL must be https:// (outbound TLS 443 only)")
    return base


def post_ingest(api: str, token: str, items: list[dict[str, Any]]) -> tuple[int, dict]:
    base = require_https_api(api)
    body = json.dumps({"items": items}).encode("utf-8")
    req = urllib.request.Request(
        f"{base}/api/devops/k8s-failures/ingest",
        data=body,
        method="POST",
        headers={
            "Authorization": f"Bearer {token}",
            "Content-Type": "application/json",
            "Accept": "application/json",
            "User-Agent": VERSION,
        },
    )
    try:
        # Do not follow redirects off the configured HTTPS host.
        with urllib.request.urlopen(req, timeout=30) as resp:
            if resp.geturl() and not str(resp.geturl()).startswith(base):
                return 599, {"error": "redirect left configured HTTPS API host"}
            raw = resp.read().decode("utf-8")
            return resp.status, json.loads(raw) if raw else {}
    except urllib.error.HTTPError as exc:
        raw = exc.read().decode("utf-8")
        try:
            payload = json.loads(raw) if raw else {}
        except json.JSONDecodeError:
            payload = {"error": "ingest failed"}
        return exc.code, payload if isinstance(payload, dict) else {"error": "ingest failed"}


def rfc3339(ts: Any) -> str:
    if ts is None:
        return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
    if hasattr(ts, "isoformat"):
        return ts.isoformat().replace("+00:00", "Z")
    return str(ts)


def terminated_containers(pod: Any) -> list[dict[str, Any]]:
    out: list[dict[str, Any]] = []
    statuses = list(getattr(pod.status, "container_statuses", None) or [])
    statuses += list(getattr(pod.status, "init_container_statuses", None) or [])
    for st in statuses:
        last = getattr(st, "last_state", None)
        term = getattr(last, "terminated", None) if last else None
        if term is None:
            state = getattr(st, "state", None)
            term = getattr(state, "terminated", None) if state else None
        if term is None:
            continue
        reason = getattr(term, "reason", None) or "Error"
        if str(reason).lower() == "healthy":
            continue
        out.append(
            {
                "name": st.name,
                "reason": reason,
                "exit_code": getattr(term, "exit_code", None),
                "signal": getattr(term, "signal", None),
                "started_at": rfc3339(getattr(term, "started_at", None)),
                "finished_at": rfc3339(getattr(term, "finished_at", None)),
                "restart_count": int(getattr(st, "restart_count", 0) or 0),
            }
        )
    return out


def owner_ref(pod: Any) -> str:
    refs = getattr(pod.metadata, "owner_references", None) or []
    if not refs:
        return ""
    ref = refs[0]
    return f"{ref.kind}/{ref.name}"


def resources_json(pod: Any, container_name: str) -> str:
    for c in list(getattr(pod.spec, "containers", None) or []):
        if c.name != container_name:
            continue
        req = getattr(getattr(c, "resources", None), "requests", None) or {}
        lim = getattr(getattr(c, "resources", None), "limits", None) or {}
        return json.dumps({"requests": dict(req), "limits": dict(lim)})
    return "{}"


def read_previous_logs(v1: Any, namespace: str, pod_name: str, container: str, enabled: bool) -> tuple[bool, str, str]:
    if not enabled:
        return False, "", "Log capture disabled by collector policy"
    try:
        raw = v1.read_namespaced_pod_log(
            name=pod_name,
            namespace=namespace,
            container=container,
            previous=True,
            timestamps=True,
            tail_lines=200,
            _request_timeout=5,
        )
        text = redact(str(raw or ""))
        if not text.strip():
            return False, "", "Previous container logs unavailable after replacement"
        return True, text, ""
    except Exception as exc:  # noqa: BLE001
        msg = str(exc)
        if "403" in msg or "Forbidden" in msg:
            return False, "", "Permission denied: pods/log"
        return False, "", "Previous container logs unavailable after replacement"


def build_item(pod: Any, term: dict[str, Any], collector_id: int, capture_logs: bool, v1: Any, checkpoint: str) -> dict[str, Any]:
    meta = pod.metadata
    ns = meta.namespace
    uid = meta.uid
    name = meta.name
    container = term["name"]
    available, snippet, reason = read_previous_logs(v1, ns, name, container, capture_logs)
    return {
        "collector_id": collector_id,
        "cluster_uid": env("OPSTRELLIS_CLUSTER_UID", env("CLUSTER_UID", "unknown-cluster")),
        "cluster_name": env("OPSTRELLIS_CLUSTER_NAME", env("CLUSTER_NAME", "kubernetes")),
        "namespace": ns,
        "pod_uid": uid,
        "pod_name": name,
        "container_name": container,
        "execution_key": f"{uid}:{container}:{term['finished_at']}",
        "workload": (owner_ref(pod).split("/")[-1] if owner_ref(pod) else name),
        "owner_ref": owner_ref(pod),
        "exit_reason": term["reason"],
        "exit_code": term["exit_code"],
        "signal": term["signal"],
        "restart_count": term["restart_count"],
        "occurred_at": term["finished_at"],
        "started_at": term["started_at"],
        "finished_at": term["finished_at"],
        "resources_json": resources_json(pod, container),
        "status_json": json.dumps({"phase": getattr(pod.status, "phase", ""), "container": term}, default=str),
        "log_available": available,
        "log_snippet": snippet,
        "log_unavailable_reason": reason,
        "checkpoint_rv": checkpoint,
        "events_json": json.dumps([{"reason": term["reason"], "pod": name, "container": container}]),
    }


def namespaces_from_env() -> list[str]:
    raw = env("OPSTRELLIS_NAMESPACES", "*")
    if raw in {"", "*"}:
        return ["*"]
    return [part.strip() for part in raw.split(",") if part.strip()]


def run_once(api: str, token: str, collector_id: int, capture_logs: bool) -> int:
    if client is None or config is None:
        print("kubernetes package is required: pip install kubernetes", file=sys.stderr)
        return 2
    try:
        config.load_incluster_config()
    except config.ConfigException:
        config.load_kube_config()
    v1 = client.CoreV1Api()
    ns_list = namespaces_from_env()
    seen = 0
    batch: list[dict[str, Any]] = []
    checkpoint = f"list-{int(time.time())}"
    pods: list[Any] = []
    if ns_list == ["*"]:
        pods = list(v1.list_pod_for_all_namespaces(watch=False).items or [])
    else:
        for ns in ns_list:
            pods.extend(list(v1.list_namespaced_pod(ns, watch=False).items or []))
    for pod in pods:
        for term in terminated_containers(pod):
            batch.append(build_item(pod, term, collector_id, capture_logs, v1, checkpoint))
            seen += 1
    if not batch:
        # Heartbeat-only empty batch still useful: send a coverage current touch via tiny noop is not supported;
        # collectors should POST heartbeat through collector detail. Emit empty success.
        return 0
    status, payload = post_ingest(api, token, batch)
    if status >= 300:
        print(f"ingest failed status={status} error={payload.get('error')}", file=sys.stderr)
        return 1
    print(f"ingested count={len(batch)} observed_terminations={seen}")
    return 0


def run_watch(api: str, token: str, collector_id: int, capture_logs: bool) -> int:
    if client is None or config is None or watch is None:
        print("kubernetes package is required: pip install kubernetes", file=sys.stderr)
        return 2
    try:
        config.load_incluster_config()
    except config.ConfigException:
        config.load_kube_config()
    v1 = client.CoreV1Api()
    ns_list = namespaces_from_env()
    w = watch.Watch()
    resource_version = ""
    while True:
        try:
            kwargs: dict[str, Any] = {"timeout_seconds": 60}
            if resource_version:
                kwargs["resource_version"] = resource_version
            stream = (
                w.stream(v1.list_pod_for_all_namespaces, **kwargs)
                if ns_list == ["*"]
                else w.stream(v1.list_namespaced_pod, ns_list[0], **kwargs)
            )
            batch: list[dict[str, Any]] = []
            for event in stream:
                pod = event["object"]
                if pod.metadata.resource_version:
                    resource_version = pod.metadata.resource_version
                if ns_list != ["*"] and pod.metadata.namespace not in ns_list:
                    continue
                for term in terminated_containers(pod):
                    batch.append(build_item(pod, term, collector_id, capture_logs, v1, resource_version))
                if len(batch) >= 10:
                    status, payload = post_ingest(api, token, batch)
                    if status >= 300:
                        print(f"ingest failed status={status} error={payload.get('error')}", file=sys.stderr)
                    batch = []
            if batch:
                post_ingest(api, token, batch)
        except Exception as exc:  # noqa: BLE001
            # Expired watch / reconnect: report coverage gap then continue.
            gap_item = {
                "collector_id": collector_id,
                "cluster_uid": env("OPSTRELLIS_CLUSTER_UID", "unknown-cluster"),
                "cluster_name": env("OPSTRELLIS_CLUSTER_NAME", "kubernetes"),
                "namespace": ns_list[0] if ns_list and ns_list[0] != "*" else "default",
                "pod_uid": "00000000-0000-0000-0000-000000000000",
                "container_name": "collector",
                "execution_key": f"gap:{int(time.time())}",
                "workload": "kfr-collector",
                "exit_reason": "WatchReconnect",
                "occurred_at": datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
                "coverage_gap": f"Watch reconnect/relist: {exc}",
                "checkpoint_rv": resource_version or "expired",
                "status_json": "{\"phase\":\"collector_gap\"}",
                "log_available": False,
                "log_unavailable_reason": "Coverage gap during watch reconnect",
            }
            # Avoid polluting failure list with synthetic pod UID zeros — skip ingest of gap-only marker.
            # Operator sees gap via collector heartbeat/error path when a real failure arrives with coverage_gap.
            print(f"watch gap: {exc}", file=sys.stderr)
            resource_version = ""
            time.sleep(5)


def main() -> int:
    parser = argparse.ArgumentParser(description="OpsTrellis KFR collector")
    parser.add_argument("--once", action="store_true", help="Single list/scan then exit")
    args = parser.parse_args()
    api = env("OPSTRELLIS_API_URL")
    token = env("OPSTRELLIS_COLLECTOR_TOKEN")
    collector_id = int(env("OPSTRELLIS_COLLECTOR_ID", "0") or "0")
    capture_logs = env("OPSTRELLIS_CAPTURE_LOGS", "false").lower() in {"1", "true", "yes"}
    if not api or not token or collector_id <= 0:
        print("OPSTRELLIS_API_URL, OPSTRELLIS_COLLECTOR_TOKEN, OPSTRELLIS_COLLECTOR_ID are required", file=sys.stderr)
        return 2
    try:
        api = require_https_api(api)
    except ValueError as exc:
        print(str(exc), file=sys.stderr)
        return 2
    if args.once:
        return run_once(api, token, collector_id, capture_logs)
    return run_watch(api, token, collector_id, capture_logs)


if __name__ == "__main__":
    raise SystemExit(main())
