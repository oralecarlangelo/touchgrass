#!/usr/bin/env python3
"""Print a bounded deployment/HPA report using an explicit kubectl context."""
import argparse
import datetime
import json
import subprocess
import re

parser = argparse.ArgumentParser()
parser.add_argument("--context", required=True)
parser.add_argument("--cluster-id", required=True)
parser.add_argument("--namespace", required=True)
parser.add_argument("--as-reader", help="Local rehearsal service account in the selected namespace")
parser.add_argument("--pods", action="store_true", help="Include Deployment-owned pods")
parser.add_argument("--log-events", action="store_true", help="Include only classified events from recent container logs")
args = parser.parse_args()
if args.log_events and not args.pods:
    parser.error("--log-events requires --pods")
command = ["kubectl", "--context", args.context, "-n", args.namespace, "--request-timeout=8s"]
if args.as_reader:
    command += ["--as", f"system:serviceaccount:{args.namespace}:{args.as_reader}"]


def resources(kind):
    result = subprocess.check_output(command + ["get", kind, "-o", "json"], timeout=15)
    return json.loads(result)["items"]


def cpu(metrics, field, key):
    for metric in metrics or []:
        resource = metric.get("resource", {})
        if resource.get("name") == "cpu":
            return resource.get(field, {}).get(key)
    return None


scaling = {}
for hpa in resources("horizontalpodautoscalers.autoscaling"):
    spec, status = hpa["spec"], hpa.get("status", {})
    target = spec["scaleTargetRef"]
    if target["kind"] != "Deployment" or target["apiVersion"] != "apps/v1":
        continue
    if target["name"] in scaling:
        raise SystemExit("Ambiguous autoscaler ownership")
    scaling[target["name"]] = {
        "minimum": spec.get("minReplicas", 1), "maximum": spec["maxReplicas"],
        "recommended": status.get("desiredReplicas") if any(
            c["type"] == "ScalingActive" and c["status"] == "True"
            for c in (status.get("conditions") or [])) else None,
        "cpu": cpu(status.get("currentMetrics", []), "current", "averageUtilization"),
        "target": cpu(spec.get("metrics", []), "target", "averageUtilization"),
        "limited": any(c["type"] == "ScalingLimited" and c["status"] == "True"
                       for c in (status.get("conditions") or [])),
    }

rows = []
for item in resources("deployments.apps"):
    metadata, status = item["metadata"], item.get("status", {})
    rows.append({
        "name": metadata["name"], "uid": metadata["uid"],
        "desired": item["spec"].get("replicas", 1), "current": status.get("replicas", 0),
        "ready": status.get("readyReplicas", 0), "available": status.get("availableReplicas", 0),
        "updated": status.get("updatedReplicas", 0), "scaling": scaling.get(metadata["name"]),
    })

def owner(item, kind):
    for ref in item["metadata"].get("ownerReferences", []):
        if ref.get("controller") and ref["kind"] == kind:
            return ref["uid"]
    return None


def log_events(pod, container):
    # Only fixed event codes and timestamps cross the observer boundary.
    events = []
    raw = subprocess.check_output(command + ["logs", pod, "-c", container, "--timestamps",
                                             "--tail=20", "--limit-bytes=4096"], timeout=10)
    for line in raw.decode(errors="replace").splitlines():
        stamp, _, message = line.partition(" ")
        if not re.fullmatch(r"[0-9T:Z.-]{20,35}", stamp):
            continue
        text = message.strip().lower().lstrip("✓✔ ")
        for prefix, code in (("ready in ", "ready"), ("starting", "starting"),
                             ("error", "error"), ("fatal", "fatal"), ("warn", "warning")):
            if text.startswith(prefix):
                events.append({"at": stamp, "event": code})
                break
    return events[-5:]


if args.pods:
    by_uid = {row["uid"]: row for row in rows}
    for row in rows:
        row["pods"] = []
    owners = {rs["metadata"]["uid"]: owner(rs, "Deployment") for rs in resources("replicasets.apps")}
    budget = 12
    for pod in resources("pods"):
        row = by_uid.get(owners.get(owner(pod, "ReplicaSet")))
        if row is None:
            continue
        status, meta = pod.get("status", {}), pod["metadata"]
        containers = []
        states = {c["name"]: c for c in status.get("containerStatuses", [])}
        for spec in pod["spec"]["containers"]:
            name = spec["name"]
            state = states.get(name, {})
            item = {"name": name, "ready": state.get("ready", False), "restarts": state.get("restartCount", 0)}
            if args.log_events:
                item["log_status"] = "deferred"
                if budget and "running" in state.get("state", {}):
                    budget -= 1
                    try:
                        item["events"] = log_events(meta["name"], name)
                        item["log_status"] = "sampled"
                    except subprocess.SubprocessError:
                        item["log_status"] = "unavailable"
            containers.append(item)
        row["pods"].append({"name": meta["name"], "uid": meta["uid"],
                            "phase": "Terminating" if meta.get("deletionTimestamp") else status.get("phase", "Unknown"),
                            "ready": any(c["type"] == "Ready" and c["status"] == "True"
                                         for c in status.get("conditions", [])),
                            "containers": containers})

report = json.dumps({"version": 1, "cluster": args.cluster_id, "namespace": args.namespace,
                     "at": datetime.datetime.now(datetime.timezone.utc).isoformat(), "deployments": rows})
if len(report) >= 256 * 1024:
    raise SystemExit("Snapshot exceeds limit")
print(report)
