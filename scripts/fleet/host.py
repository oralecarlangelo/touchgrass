#!/usr/bin/env python3
"""Print one machine report from explicit local operator configuration."""
import concurrent.futures
import datetime
import http.client
import json
import os
import re
import socket
import subprocess
import sys
import time


def check(spec):
    kind, name = spec["kind"], spec["name"]
    host = spec.get("host", "127.0.0.1")
    state = "unknown"
    try:
        if kind == "http":
            connection = http.client.HTTPConnection(host, spec["port"], timeout=2)
            try:
                connection.request("GET", spec.get("path", "/"))
                ok = 200 <= connection.getresponse().status < 300
            finally:
                connection.close()
        elif kind == "tcp":
            with socket.create_connection((host, spec["port"]), timeout=2):
                ok = True
        else:
            target = spec.get("target", name)
            commands = {
                "systemd": ["systemctl", "is-active", "--", target],
                "docker": ["docker", "inspect", "--type", "container", "--format",
                           "{{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}", "--", target],
                "postgres": ["pg_isready", "-q", "-h", host, "-p", str(spec.get("port", 5432)), "-t", "2"],
                "redis": ["redis-cli", "-h", host, "-p", str(spec.get("port", 6379)), "PING"],
            }
            result = subprocess.run(commands[kind], timeout=3, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
            expected = {"docker": [b"healthy", b"running"], "systemd": [b"active"], "redis": [b"PONG"], "postgres": [b""]}
            ok = result.returncode == 0 and result.stdout.strip() in expected[kind]
            if kind == "docker" and result.returncode:
                return dict(name=name, kind=kind, state=state)
        state = "ready" if ok else "failed"
    except (OSError, http.client.HTTPException, subprocess.SubprocessError):
        pass
    return dict(name=name, kind=kind, state=state)


def metrics():
    def cpu():
        with open("/proc/stat") as stream:
            ticks = [int(n) for n in stream.readline().split()[1:9]]
        return sum(ticks), ticks[3] + ticks[4]

    disk = os.statvfs("/")
    result = {"disk_percent": round(100 * (1 - disk.f_bavail / disk.f_blocks), 1)}
    if not os.path.isfile("/proc/stat"):
        return result
    start, idle = cpu()
    time.sleep(1)
    end, rest = cpu()
    if end > start:
        result["cpu_percent"] = round(100 * (1 - (rest - idle) / (end - start)), 1)
    with open("/proc/meminfo") as stream:
        mem = {line.split(":")[0]: int(line.split()[1]) for line in stream}
    if mem.get("MemTotal") and "MemAvailable" in mem:
        result["memory_percent"] = round(100 * (1 - mem["MemAvailable"] / mem["MemTotal"]), 1)
    return result


def main():
    with open(sys.argv[1]) as stream:
        config = json.load(stream)
    specs = config["checks"]
    names = [item["name"] for item in specs]
    if (not 1 <= len(specs) <= 32 or len(set(names)) != len(names) or config["primary"] not in names
            or any(not re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}", name) for name in names)):
        raise SystemExit("Invalid inventory or primary check")
    with concurrent.futures.ThreadPoolExecutor(max_workers=8) as pool:
        pending = pool.map(check, specs)
        report = metrics()
        report["checks"] = list(pending)
    primary = report["checks"][names.index(config["primary"])]
    report["state"] = {"ready": "active", "failed": "failed", "unknown": "unknown"}[primary["state"]]
    if primary["kind"] in ("http", "postgres", "redis") and primary["state"] != "unknown":
        report["probe"] = primary["state"]
    report["at"] = datetime.datetime.now(datetime.timezone.utc).isoformat()
    print(json.dumps(report, separators=(",", ":")))


if __name__ == "__main__":
    main()
