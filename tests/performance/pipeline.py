"""Benchmark fresh, isolated Compose stacks; never reuses the demo's volumes."""

import argparse
import json
import platform
import subprocess
import tempfile
import time
import urllib.request
import uuid
from datetime import UTC, datetime
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]


def command(args):
    result = subprocess.run(
        args, cwd=ROOT, text=True, capture_output=True, timeout=180, check=False
    )
    if result.returncode:
        raise RuntimeError(result.stderr or result.stdout)
    return result.stdout.strip()


def request(base, path):
    req = urllib.request.Request(
        base + path, headers={"Authorization": "Bearer simulation-only"}
    )
    with urllib.request.urlopen(req, timeout=10) as response:
        return json.load(response)


def await_state(base, predicate, timeout=120):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        try:
            state = request(base, "/status")
            if predicate(state):
                return state
        except OSError:
            pass
        time.sleep(0.25)
    raise TimeoutError("Gateway did not reach the required state")


def trial(size, warmup, duration):
    project = "nexus-scale-" + uuid.uuid4().hex[:10]
    config = {
        "services": {
            "broker": {
                "image": "eclipse-mosquitto:2",
                "volumes": [
                    str(ROOT / "infrastructure/docker/mosquitto.conf")
                    + ":/mosquitto/config/mosquitto.conf:ro",
                    "mqtt:/mosquitto/data",
                ],
            },
            "db": {
                "image": "postgres:17-alpine",
                "environment": {
                    "POSTGRES_PASSWORD": "local-demo",
                    "POSTGRES_DB": "nexus",
                },
                "volumes": ["pg:/var/lib/postgresql/data"],
                "healthcheck": {
                    "test": ["CMD", "pg_isready", "-U", "postgres"],
                    "interval": "1s",
                    "retries": 60,
                },
            },
            "api": {
                "image": "nexus-api",
                "environment": {
                    "DATABASE": "Host=db;Database=nexus;Username=postgres;Password=local-demo",
                    "TOKEN": "simulation-only",
                    "ALLOW_FIXTURES": "true",
                },
                "depends_on": {"db": {"condition": "service_healthy"}},
                "ports": ["127.0.0.1::8080"],
                "networks": ["default", "viewer"],
            },
            "gateway": {
                "image": "nexus-gateway",
                "environment": {
                    "ROLE": "edge",
                    "TOKEN": "simulation-only",
                    "FLEET_SIZE": str(size),
                    "UPLOAD_BATCH": "100",
                    "UPLOAD_INTERVAL_MS": "20",
                },
                "volumes": ["edge:/data"],
                "depends_on": ["broker", "api"],
                "ports": ["127.0.0.1::8080"],
                "networks": ["default", "viewer"],
            },
            "simulator": {
                "image": "nexus-gateway",
                "environment": {"ROLE": "simulator", "FLEET_SIZE": str(size)},
                "volumes": ["sim:/data"],
                "depends_on": ["broker", "gateway"],
            },
        },
        "volumes": {name: {} for name in ["pg", "edge", "sim", "mqtt"]},
        "networks": {"default": {"internal": True}, "viewer": {}},
    }
    with tempfile.TemporaryDirectory(prefix=project) as directory:
        path = Path(directory) / "compose.json"
        path.write_text(json.dumps(config))
        compose = ["docker", "compose", "-p", project, "-f", str(path)]
        try:
            command(compose + ["up", "-d"])
            edge = "http://" + command(compose + ["port", "gateway", "8080"])
            api = "http://" + command(compose + ["port", "api", "8080"])
            await_state(edge, lambda s: s["stored"] >= size)
            time.sleep(warmup)
            start = request(edge, "/status")
            begin = time.monotonic()
            resources = []
            ids = command(compose + ["ps", "-q"]).splitlines()
            while time.monotonic() - begin < duration:
                resources.append(
                    {
                        "elapsed": round(time.monotonic() - begin, 2),
                        "containers": [
                            json.loads(line)
                            for line in command(
                                [
                                    "docker",
                                    "stats",
                                    "--no-stream",
                                    "--format",
                                    "{{json .}}",
                                    *ids,
                                ]
                            ).splitlines()
                        ],
                    }
                )
                time.sleep(min(2, max(0, duration - (time.monotonic() - begin))))
            end = request(edge, "/status")
            elapsed = time.monotonic() - begin
            command(compose + ["stop", "simulator"])
            final = await_state(edge, lambda s: s["pending"] == 0)
            expected = {e["eventId"] for e in request(edge, "/history?cycles=900")}
            stored, cursor = set(), 0
            while True:
                page = request(api, "/api/v1/events?cursor=" + str(cursor))
                if not page:
                    break
                stored.update(e["eventId"] for e in page)
                cursor = page[-1]["cursor"]
            assert len(expected) == final["accepted"], "Trial exceeded history window"
            assert expected == stored, "Edge/cloud event identities differ"
            assert final["missing"] == 0 and final["rejected"] == 0, final
            low, high = start["accepted"] // size, end["accepted"] // size
            sql = f"SELECT json_build_object('samples',count(*),'p50',percentile_cont(0.5) WITHIN GROUP (ORDER BY extract(epoch FROM received-observed)*1000),'p95',percentile_cont(0.95) WITHIN GROUP (ORDER BY extract(epoch FROM received-observed)*1000),'p99',percentile_cont(0.99) WITHIN GROUP (ORDER BY extract(epoch FROM received-observed)*1000)) FROM telemetry WHERE seq>{low} AND seq<={high}"
            latency = json.loads(
                command(
                    compose
                    + [
                        "exec",
                        "-T",
                        "db",
                        "psql",
                        "-U",
                        "postgres",
                        "-d",
                        "nexus",
                        "-Atc",
                        sql,
                    ]
                )
            )
            return {
                "machines": size,
                "warmup_seconds": warmup,
                "measurement_seconds": elapsed,
                "accepted_events_per_second": (end["accepted"] - start["accepted"])
                / elapsed,
                "acknowledged_events_per_second": (end["stored"] - start["stored"])
                / elapsed,
                "pending_at_measurement_end": end["pending"],
                "reconciled_ids": len(expected),
                "generated_to_insert_ms": latency,
                "upload_roundtrip_ms": end["uploadPercentiles"],
                "resource_samples": resources,
            }
        except Exception:
            print(command(compose + ["logs", "--tail", "20"]), flush=True)
            raise
        finally:
            command(compose + ["down", "--volumes", "--remove-orphans"])


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--warmup", type=int, default=10)
    parser.add_argument("--duration", type=int, default=30)
    parser.add_argument("--machines", type=int, nargs="+", default=[10, 100, 1000])
    parser.add_argument(
        "--output", type=Path, default=ROOT / "docs/benchmarks/pipeline.json"
    )
    args = parser.parse_args()
    if args.warmup < 0 or args.duration < 1 or args.warmup + args.duration > 600:
        parser.error("Require 0–600 total seconds and a positive measurement duration")
    if any(n < 1 or n > 1000 for n in args.machines):
        parser.error("Machine counts must be between 1 and 1000")
    results = {
        "recorded_at": datetime.now(UTC).isoformat(),
        "host": platform.platform(),
        "seed": 42,
        "source_revision": command(["git", "rev-parse", "HEAD"]),
        "working_tree_modified": bool(command(["git", "status", "--porcelain"])),
        "docker": command(["docker", "version", "--format", "{{.Server.Version}}"]),
        "trials": [],
    }
    for size in args.machines:
        result = trial(size, args.warmup, args.duration)
        results["trials"].append(result)
        args.output.parent.mkdir(parents=True, exist_ok=True)
        args.output.write_text(json.dumps(results, indent=2) + "\n")
        print(
            json.dumps({k: v for k, v in result.items() if k != "resource_samples"}),
            flush=True,
        )
