#!/usr/bin/env python3
"""Outbound Cloud Connectivity Investigator probe agent.

Fetches expiring signed jobs over TLS 443. No inbound listener.
Bounded operations only: DNS, TCP connect, TLS handshake with validation.
No HTTP body, login, packet capture, or port scanning.
"""

from __future__ import annotations

import argparse
import ipaddress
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


def always_blocked_ip(ip: str) -> bool:
    try:
        addr = ipaddress.ip_address(ip)
    except ValueError:
        return True
    if addr.is_loopback or addr.is_link_local or addr.is_unspecified or addr.is_multicast:
        return True
    if addr.version == 4 and str(addr).startswith("169.254."):
        return True
    return False


def private_ip(ip: str) -> bool:
    try:
        return ipaddress.ip_address(ip).is_private
    except ValueError:
        return False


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


def not_checked(*names: str) -> list[dict]:
    return [phase(name, "not_checked", "Not checked for this run.") for name in names]


def run_probe(host: str, port: int, protocol: str, connect_timeout: float, allow_private: bool = False) -> dict:
    limitations = [
        "A successful probe proves only the tested source, destination, protocol, and time.",
        "DNS success with a TCP timeout does not identify a firewall as the definite cause.",
    ]
    phases: list[dict] = []
    host = (host or "").strip()
    if not host or "://" in host or "/" in host or " " in host:
        phases.append(phase("dns", "failed", "hostname must be a bare hostname or IP", error_category="invalid_host"))
        phases.extend(not_checked("routing", "tcp", "tls"))
        return {
            "phases": phases,
            "verdict": "blocked",
            "headline": "Invalid destination hostname",
            "explanation": "Hostname must not include a scheme, path, or embedded port.",
            "limitations": limitations,
            "status": "completed",
        }

    started = time.time()
    try:
        infos = socket.getaddrinfo(host, None, type=socket.SOCK_STREAM)
        latency = int((time.time() - started) * 1000)
        addrs = sorted({item[4][0] for item in infos})
        approved: list[str] = []
        for ip in addrs:
            if always_blocked_ip(ip):
                phases.append(
                    phase(
                        "dns",
                        "failed",
                        "DNS resolved to a disallowed address (loopback, link-local, or metadata)",
                        latency_ms=latency,
                        evidence=", ".join(addrs),
                        error_category="rebinding_or_blocked",
                    )
                )
                phases.extend(not_checked("routing", "tcp", "tls"))
                return {
                    "phases": phases,
                    "verdict": "blocked",
                    "headline": "Resolved destination blocked by policy",
                    "explanation": "Every resolved address is rechecked before connect; loopback/link-local/metadata targets are never dialled.",
                    "limitations": limitations,
                    "status": "completed",
                }
            if private_ip(ip) and not allow_private:
                phases.append(
                    phase(
                        "dns",
                        "failed",
                        "DNS resolved to a private address that is not allowlisted",
                        latency_ms=latency,
                        evidence=", ".join(addrs),
                        error_category="rebinding_or_blocked",
                    )
                )
                phases.extend(not_checked("routing", "tcp", "tls"))
                return {
                    "phases": phases,
                    "verdict": "blocked",
                    "headline": "Resolved destination blocked by policy",
                    "explanation": "Private destinations require an explicit allowlist policy.",
                    "limitations": limitations,
                    "status": "completed",
                }
            approved.append(ip)
        phases.append(
            phase("dns", "checked", f"Resolved {len(addrs)} address(es)", latency_ms=latency, evidence=", ".join(addrs))
        )
    except socket.gaierror as exc:
        latency = int((time.time() - started) * 1000)
        detail = str(exc)
        category = "nxdomain" if "not known" in detail.lower() or "nodename" in detail.lower() else "dns_failure"
        phases.append(phase("dns", "failed", detail, latency_ms=latency, error_category=category))
        phases.extend(not_checked("routing", "tcp", "tls"))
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
        phases.extend(not_checked("tcp", "tls"))
        return {
            "phases": phases,
            "verdict": "reachable",
            "headline": "DNS resolution succeeded",
            "explanation": "DNS resolved successfully. TCP and TLS were not requested.",
            "limitations": limitations,
            "status": "completed",
        }

    if not approved:
        phases.extend(not_checked("tcp", "tls"))
        return {
            "phases": phases,
            "verdict": "blocked",
            "headline": "Resolved destination blocked by policy",
            "explanation": "No approved address remained after policy recheck.",
            "limitations": limitations,
            "status": "completed",
        }

    # Dial the first approved IP only — do not re-resolve the hostname (DNS rebinding TOCTOU).
    dial_ip = approved[0]
    started = time.time()
    try:
        sock = socket.create_connection((dial_ip, port), timeout=connect_timeout)
    except OSError as exc:
        latency = int((time.time() - started) * 1000)
        detail = f"{exc} (dialled {dial_ip}:{port})"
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
    phases.append(phase("tcp", "checked", f"TCP handshake completed to {dial_ip}:{port}", latency_ms=latency))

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
        detail = str(exc)
        category = "hostname_mismatch_or_cert" if "certificate" in detail.lower() or "hostname" in detail.lower() else "tls_failure"
        headline = "TLS certificate validation failed" if category == "hostname_mismatch_or_cert" else "TLS handshake failed"
        try:
            sock.close()
        except OSError:
            pass
        phases.append(phase("tls", "failed", detail, latency_ms=latency, error_category=category))
        return {
            "phases": phases,
            "verdict": "blocked",
            "headline": headline,
            "explanation": "TCP succeeded but TLS validation failed. TLS validation remains enabled.",
            "limitations": limitations,
            "status": "completed",
        }


def poll_once(api: str, token: str) -> bool:
    try:
        payload = api_request(api, "/api/connectivity/agent/jobs", token)
    except urllib.error.HTTPError as exc:
        if exc.code == 204:
            return False
        raise
    job = payload.get("job") or {}
    job_id = job.get("id")
    task = job.get("task") or {}
    if isinstance(task, str):
        task = json.loads(task)
    if not job_id:
        return False
    host = str(task.get("destination_host") or "")
    port = int(task.get("destination_port") or 443)
    protocol = str(task.get("protocol") or "tls").lower()
    timeout = float(task.get("connect_timeout_sec") or 5)
    allow_private = bool(task.get("allow_private"))
    result = run_probe(host, port, protocol, timeout, allow_private=allow_private)
    api_request(api, f"/api/connectivity/agent/jobs/{job_id}/result", token, method="POST", body=result)
    return True


def heartbeat(api: str, token: str) -> None:
    api_request(api, "/api/connectivity/agent/heartbeat", token, method="POST", body={})


def main() -> int:
    parser = argparse.ArgumentParser(description="OpsTrellis connectivity probe agent")
    parser.add_argument("--poll", action="store_true", help="Poll for jobs continuously")
    parser.add_argument("--once", action="store_true", help="Claim at most one job")
    args = parser.parse_args()

    api = env_text("OPSTRELLIS_API_URL")
    token = env_text("CONNECTIVITY_AGENT_TOKEN")
    if not api or not token:
        print("OPSTRELLIS_API_URL and CONNECTIVITY_AGENT_TOKEN are required", file=sys.stderr)
        return 2

    if args.once:
        heartbeat(api, token)
        poll_once(api, token)
        return 0

    if not args.poll:
        parser.print_help()
        return 2

    while True:
        try:
            heartbeat(api, token)
            poll_once(api, token)
        except Exception as exc:  # noqa: BLE001 — keep agent looping
            print(f"agent error: {exc}", file=sys.stderr)
        time.sleep(3)


if __name__ == "__main__":
    raise SystemExit(main())
