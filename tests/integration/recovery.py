"""Run only against the disposable local Compose project."""

import json
import os
import subprocess
import time
import urllib.request as http
from http.client import HTTPException


def request(path, body=None, api=False):
    base = "http://127.0.0.1:" + ("5080/api/v1" if api else "8080")
    headers = {
        "Authorization": "Bearer " + os.getenv("NEXUS_TOKEN", "simulation-only"),
        "Content-Type": "application/json",
    }
    req = http.Request(
        base + path, None if body is None else json.dumps(body).encode(), headers
    )
    with http.urlopen(req, timeout=6) as response:
        return json.loads(response.read() or "null")


def wait(predicate, seconds=30):
    deadline = time.monotonic() + seconds
    while time.monotonic() < deadline:
        try:
            state = request("/status")
            if predicate(state):
                return state
        except (OSError, HTTPException):
            pass
        time.sleep(0.25)
    raise TimeoutError("condition not reached")


def restart(service):
    subprocess.run(["docker", "compose", "restart", service], check=True)


if __name__ == "__main__":
    start = wait(lambda s: s["accepted"] and not s["pending"])
    request("/outage", {})
    before = wait(lambda s: s["pending"] >= 30)
    restart("gateway")
    after = wait(lambda s: s["mode"] == "OFFLINE" and s["pending"] > before["pending"])
    assert after["stored"] == before["stored"]
    print("restart", before["pending"], after["pending"], flush=True)
    restart("broker")
    peak = wait(lambda s: s["pending"] >= 100)
    assert peak["stored"] == before["stored"]
    history = request("/history")
    events = [e for e in history if e["sequenceNumber"] > before["stored"] // 10]
    group = [events[-1], events[0]]

    def send(batch):
        return request("/telemetry/batches", batch, True)

    result = send(group + [{"schemaVersion": 2}])
    assert result["rejected"] == [2] and len(result["accepted"]) == 2, result
    assert send(group)["duplicates"] == 2
    assert any(row["missing"] for row in request("/synchronization/status", api=True))
    print("partial, duplicate and out-of-order receipts verified", flush=True)
    recovering = wait(lambda s: s["mode"] == "RECOVERING", 75)
    t = time.monotonic()
    final = wait(lambda s: s["pending"] == 0 and s["mode"] == "ONLINE", 60)
    print(
        "backlog",
        recovering["pending"],
        "drained in",
        round(time.monotonic() - t, 2),
        "seconds",
    )
    cloud = request("/synchronization/status", api=True)
    assert len(cloud) == 10 and all(
        row["missing"] == 0 and row["high"] >= final["accepted"] // 10 for row in cloud
    )
    target = final["accepted"]
    cursor = 0
    stored = set()
    while len(stored) < target:
        page = request("/events?cursor=" + str(cursor), api=True)
        assert page
        stored.update(e["eventId"] for e in page)
        cursor = page[-1]["cursor"]
    for m in final["machines"]:
        for n in range(1, target // 10 + 1):
            assert f"demo-001/{m['machineId']}/{n}" in stored
    print("reconciled", target, "IDs")
