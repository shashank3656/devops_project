#!/usr/bin/env python3
"""Outbound Cloud Connectivity Investigator probe agent.

Fetches expiring signed jobs over TLS 443. No inbound listener.
Bounded operations only: DNS, TCP connect, TLS handshake with validation.
No HTTP body, login, packet capture, or port scanning.
"""

from __future__ import annotations

import argparse
import json
import os
import socket
import ssl
import sys
import time
import urllib.error
import urllib.request
from datetime import datetime, timezone


def env_text(name: str, default: str = "") -> str:
    return (os.environ.get(name) or default).strip()


def utc_now() -> str:
    return datetime.now(timezone.utc).replace(microsecond=0).isoformat().replace("+00:00", "Z")


def api_request(api: str, path: str, token: str, method: str = "GET", body: dict | None = None) -> dict:
    url = api.rstrip("/") + path
    data = None if body is None else json.dumps(body).encode("utf-8")
    headers = {
        "Accept": "application/json",
        "X-Connectivity-Agent-Token": token,
    }
    if data is not None:
        headers["Content-Type"] = "application/json"
    req = urllib.request.Request(url, data=data, headers=headers, method=method)
    with urllib.request.urlopen(req, timeout=30) as resp:
        return json.loads(resp.read().decode("utf-8"))


def blocked_target(host: str) -> str | None:
    host = (host or "").strip().lower()
    if not host:
        return "destination host is required"
    if host in {"localhost", "metadata", "metadata.google.internal"} or host.endswith(".local"):
        return "localhost, link-local metadata, and .local names are blocked"
    if host.startswith("169.254.") or host == "169.254.169.254":
        return "link-local and cloud metadata addresses are blocked"
    try:
        infos = socket.getaddrinfo(host, None)
    except socket.gaierror:
        return None
    for info in infos:
        ip = info[4][0]
        if ip.startswith("127.") or ip.startswith("169.254.") or ip == "::1":
            return "resolved destination is loopback or link-local (possible rebinding)"
    return None


def phase(name: str, state: str, detail: str, **extra) -> dict:
    item = {
        "phase": name,
        "mode": "live",
        "state": state,
        "detail": detail,
        "occurred_at": utc_now(),
    }
    item.update(extra)
    return item


def run_probe(host: str, port: int, protocol: str, connect_timeout: float) -> dict:
    limitations = [
        "A successful probe proves only the tested source, destination, protocol, and time.",
        "DNS success with a TCP timeout does not identify a firewall as the definite cause.",
    ]
    phases: list[dict] = []
    reason = blocked_target(host)
    if reason:
        phases.append(phase("dns", "failed", reason, error_category="rebinding_or_blocked"))
        return {
            "phases": phases,
            "verdict": "blocked",
            "headline": "Resolved destination blocked by policy",
            "explanation": reason,
            "limitations": limitations,
            "status": "completed",
        }

    started = time.time()
    try:
        infos = socket.getaddrinfo(host, port, type=socket.SOCK_STREAM)
        latency = int((time.time() - started) * 1000)
        addrs = sorted({item[4][0] for item in infos})
        for ip in addrs:
            if ip.startswith("127.") or ip.startswith("169.254."):
                phases.append(
                    phase(
                        "dns",
                        "failed",
                        "DNS resolved to a disallowed address",
                        latency_ms=latency,
                        evidence=", ".join(addrs),
                        error_category="rebinding_or_blocked",
                    )
                )
                return {
                    "phases": phases,
                    "verdict": "blocked",
                    "headline": "Resolved destination blocked by policy",
                    "explanation": "Agent rejected DNS rebinding or unapproved redirect targets.",
                    "limitations": limitations,
                    "status": "completed",
                }
        phases.append(
            phase("dns", "checked", f"Resolved {len(addrs)} address(es)", latency_ms=latency, evidence=", ".join(addrs))
        )
    except socket.gaierror as exc:
        latency = int((time.time() - started) * 1000)
        detail = str(exc)
        category = "nxdomain" if "not known" in detail.lower() or "nodename" in detail.lower() else "dns_failure"
        phases.append(phase("dns", "failed", detail, latency_ms=latency, error_category=category))
        phases.extend(
            [
                phase("routing", "not_checked", "Not checked for this run."),
                phase("tcp", "not_checked", "Not checked for this run."),
                phase("tls", "not_checked", "Not checked for this run."),
            ]
        )
        return {
            "phases": phases,
            "verdict": "blocked",
            "headline": "DNS resolution failed",
            "explanation": "The destination hostname did not resolve from the probe source.",
            "limitations": limitations,
            "status": "completed",
        }

    phases.append(
        phase(
            "routing",
            "not_checked",
            "Intermediate hops are not invented. Use provider static analysis for routing/security evidence where supported.",
        )
    )

    if protocol == "dns":
        phases.extend(
            [
                phase("tcp", "not_checked", "Not checked for this run."),
                phase("tls", "not_checked", "Not checked for this run."),
            ]
        )
        return {
            "phases": phases,
            "verdict": "reachable",
            "headline": "DNS resolution succeeded",
            "explanation": "DNS resolved successfully. TCP and TLS were not requested.",
            "limitations": limitations,
            "status": "completed",
        }

    started = time.time()
    try:
        sock = socket.create_connection((host, port), timeout=connect_timeout)
    except OSError as exc:
        latency = int((time.time() - started) * 1000)
        detail = str(exc)
        lower = detail.lower()
        category = "timeout" if "timed out" in lower else "connection_refused" if "refused" in lower else "tcp_failure"
        headline = "TCP connection timed out" if category == "timeout" else "TCP connection failed"
        phases.append(phase("tcp", "failed", detail, latency_ms=latency, error_category=category))
        phases.append(phase("tls", "not_checked", "Not checked for this run."))
        return {
            "phases": phases,
            "verdict": "blocked",
            "headline": headline,
            "explanation": "The probe source could not complete a TCP handshake to the tested destination and port.",
            "limitations": limitations,
            "status": "completed",
        }

    latency = int((time.time() - started) * 1000)
    phases.append(phase("tcp", "checked", "TCP handshake completed", latency_ms=latency))

    if protocol == "tcp":
        sock.close()
        phases.append(phase("tls", "not_checked", "TLS was not requested for this run."))
        return {
            "phases": phases,
            "verdict": "reachable",
            "headline": "TCP connection succeeded",
            "explanation": "TCP handshake completed from the registered probe source. TLS was not tested.",
            "limitations": limitations,
            "status": "completed",
        }

    started = time.time()
    try:
        context = ssl.create_default_context()
        tls_sock = context.wrap_socket(sock, server_hostname=host)
        cert = tls_sock.getpeercert()
        tls_sock.close()
        latency = int((time.time() - started) * 1000)
        subject = ""
        if cert:
            subject = str(cert.get("subject", ""))
        phases.append(
            phase(
                "tls",
                "checked",
                "TLS handshake and hostname validation succeeded",
                latency_ms=latency,
                evidence=subject,
            )
        )
        return {
            "phases": phases,
            "verdict": "reachable",
            "headline": "TLS connection succeeded",
            "explanation": "DNS, TCP, and TLS phases completed from the registered probe source.",
            "limitations": limitations,
            "status": "completed",
        }
    except ssl.SSLError as exc:
        latency = int((time.time() - started) * 1000)
        phases.append(
            phase(
                "tls",
                "failed",
                str(exc),
                latency_ms=latency,
                error_category="hostname_mismatch_or_cert",
            )
        )
        try:
            sock.close()
        except OSError:
            pass
        return {
            "phases": phases,
            "verdict": "blocked",
            "headline": "TLS certificate validation failed",
            "explanation": "TCP succeeded but TLS validation failed. TLS validation remains enabled.",
            "limitations": limitations,
            "status": "completed",
        }


def process_once(api: str, token: str) -> int:
    api_request(api, "/api/connectivity/agent/heartbeat", token, method="POST", body={})
    payload = api_request(api, "/api/connectivity/agent/jobs", token)
    job = payload.get("job")
    if not job:
        return 0
    task = job.get("task") or {}
    host = str(task.get("destination_host") or "")
    port = int(task.get("destination_port") or 443)
    protocol = str(task.get("protocol") or "tls").lower()
    timeout = float(task.get("connect_timeout_sec") or 5)
    # Re-validate destination before probing.
    reason = blocked_target(host)
    if reason:
        result = {
            "phases": [phase("dns", "failed", reason, error_category="rebinding_or_blocked")],
            "verdict": "blocked",
            "headline": "Destination rejected by agent policy",
            "explanation": reason,
            "limitations": ["Agent revalidates resolved destination and rejects DNS rebinding."],
            "status": "completed",
        }
    else:
        result = run_probe(host, port, protocol, timeout)
    job_id = int(job["job_id"])
    api_request(api, f"/api/connectivity/agent/jobs/{job_id}/result", token, method="POST", body=result)
    print(json.dumps({"job_id": job_id, "headline": result.get("headline"), "verdict": result.get("verdict")}))
    return 1


def main() -> int:
    parser = argparse.ArgumentParser(description="Connectivity probe agent")
    parser.add_argument("--api", default="")
    parser.add_argument("--token", default="")
    parser.add_argument("--poll", action="store_true")
    parser.add_argument("--interval", type=float, default=5.0)
    args = parser.parse_args()
    api = args.api or env_text("OPSTRELLIS_API_URL", "http://localhost:8080")
    token = args.token or env_text("CONNECTIVITY_AGENT_TOKEN")
    if not token:
        print("Set CONNECTIVITY_AGENT_TOKEN", file=sys.stderr)
        return 1
    if not args.poll:
        process_once(api, token)
        return 0
    while True:
        try:
            process_once(api, token)
        except (urllib.error.URLError, TimeoutError, json.JSONDecodeError, KeyError, ValueError) as exc:
            print(str(exc), file=sys.stderr)
        time.sleep(max(1.0, args.interval))


if __name__ == "__main__":
    raise SystemExit(main())
