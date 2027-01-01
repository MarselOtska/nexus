"""Compare a complete committed edge prefix with destination IDs."""

import json
import os
import time
import urllib.request as http


def get(path, api=False):
    base = "http://127.0.0.1:" + ("5080/api/v1" if api else "8080")
    req = http.Request(
        base + path,
        headers={
            "Authorization": "Bearer " + os.getenv("NEXUS_TOKEN", "simulation-only")
        },
    )
    with http.urlopen(req, timeout=10) as res:
        return json.load(res)


state = get("/status")
if not state["machines"] or state["missing"]:
    raise SystemExit("Empty or incomplete edge stream")
targets = {m["machineId"]: m["sequenceNumber"] for m in state["machines"]}
expected = {
    f"demo-001/{m}/{n}" for m, high in targets.items() for n in range(1, high + 1)
}
deadline = time.monotonic() + 35
cursor = 0
while expected:
    page = get("/events?cursor=" + str(cursor), True)
    if not page:
        if time.monotonic() >= deadline:
            break
        time.sleep(0.25)
        continue
    expected.difference_update(e["eventId"] for e in page)
    cursor = page[-1]["cursor"]
if expected:
    raise SystemExit(f"{len(expected)} missing, first examples {sorted(expected)[:5]}")
print(
    f"Reconciled {sum(targets.values())} synthetic identifiers through cycle {min(targets.values())}"
)
