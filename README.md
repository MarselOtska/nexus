![NEXUS — Intelligence at the edge. Reliability beyond the cloud.](docs/media/banner.svg)

# NEXUS

**The factory keeps running when the cloud disappears.**

Designed and built by **[Marsel Otska](https://github.com/MarselOtska)** · [MIT license](LICENSE)

NEXUS is an open-source industrial digital twin with an offline-first edge gateway. Ten simulated machines stream live telemetry into a 3D factory. Cut the network and the gateway keeps accepting readings into a durable local queue. Kill the gateway mid-outage and the queue is still there. Reconnect, and every accepted event is checked by ID against PostgreSQL.

![Live demo: the link drops, events queue at the edge, then the backlog drains after the link is restored](docs/media/demo.gif)

| Measured locally | Result |
|---|---|
| Throughput at 1,000 simulated machines | 968.9 events/s, P95 415 ms from source to database, with 900 events still queued at cutoff and then drained |
| Throughput at 100 simulated machines | 97.0 events/s, P95 38.2 ms from source to database |
| Recovery after an outage, gateway and broker restarts | 590 queued events drained in 19.4 s (`make integration`, 31 December 2026) |
| Events lost in the reconciled runs | 0 |

These are short single trials on one laptop with synthetic data. The [benchmark notes](docs/benchmarks/README.md) give the hardware, method and limits.

[Architecture](docs/architecture/README.md) · [Benchmarks](docs/benchmarks/README.md) · [Deployment](docs/runbooks/deployment.md) · [Full-quality recording](docs/media/demo.webm)

## Highlights

- **No silent loss.** The gateway commits to SQLite before it confirms a reading, and clears it only after PostgreSQL commits.
- **Safe to repeat.** Delivery is at least once. Unique event IDs and payload checks stop duplicates from creating extra rows.
- **Failure you can press a button for.** Six scenarios inject outages, crashes, duplicates and disorder, then compare expected and observed outcomes.
- **Answers with evidence.** A read-only assistant links each answer to the stored events behind it. It cannot run arbitrary SQL or control a machine.
- **Runs offline.** One Docker command, with no cloud account and no AI key.

## Screenshots

### 3D digital twin
![Digital twin with live temperature labels on all ten machines](docs/media/twin.png)

### Machine details with history, warnings and simulated maintenance
![Motor 002 focused in the factory beside its readings and temperature history](docs/media/machine.png)

### Resilience lab
![Resilience scenarios marked passed with expected and observed outcomes](docs/media/resilience.png)

### Assistant and anomaly model comparison
![Assistant answer with linked evidence above the model comparison table](docs/media/assistant.png)

<details>
<summary>More: factory overview, observability and mobile</summary>

![Factory overview with equipment and power trend](docs/media/overview.png)
![Service status and batch latency](docs/media/observability.png)
<img src="docs/media/view-390.png" width="300" alt="Factory overview on a phone">

</details>

## Technologies

| Area | Built with |
|---|---|
| Edge gateway and simulator | Go 1.27, SQLite (WAL), MQTT with Eclipse Paho and Mosquitto |
| Operations API | C#, ASP.NET Core 10, Entity Framework Core, SignalR, OpenAPI |
| Data | PostgreSQL 17, optional TimescaleDB |
| Anomaly detection | Python 3.12, FastAPI, scikit-learn, River |
| Dashboard | React 19, TypeScript, Vite, Tailwind CSS, Motion, TanStack Query, Zustand, ECharts |
| 3D | Three.js, React Three Fiber, Drei, Blender |
| Observability | OpenTelemetry, Jaeger, Prometheus, Grafana |
| Testing | Go race and property tests, xUnit, Testcontainers, pytest, Playwright, k6 |
| Delivery | Docker Compose, GitHub Actions, Terraform template for Azure (never applied) |

## Run the factory

Install Docker with Compose v2 and start the engine. From the repository root run

```sh
docker compose up --build
```

Open [Factory 001](http://127.0.0.1:8080) after the first readings appear. For detached startup use `make demo`. The app serves its own fonts and models. The initial build downloads dependencies. Use this isolated local lab only with synthetic traffic.

1. Open **Resilience lab** and select **Disconnect for 60s**. Confirm that accepted readings keep rising while acknowledged readings stay flat.
2. Run `docker compose restart gateway` during the outage. After reconnection the queue still includes the previously accepted events. The lab's worker restart is a lighter in-process test.
3. Let the timer expire or select **Restore link**. Uploads resume in batches of up to 40. Run `make reconcile` to compare a fixed edge snapshot with the API. A recent cycle may still be in flight.
4. Select **Replay latest batch** to exercise duplicate handling. Select **Inject thermal spike** to flag motor-002 for 20 seconds. Inspect its readings in the twin or equipment table.

For automated verification run `make integration` against an idle local stack. This takes roughly 90 seconds and restarts the local gateway and broker. Avoid simultaneous fault scenarios. Run `docker compose down` to stop the core stack and retain volumes.

## System

```mermaid
flowchart LR
  S[Go simulator + outbox] -->|MQTT QoS 1| B[Mosquitto]
  B --> G[Go gateway]
  G <-->|durable queue| Q[(SQLite WAL)]
  G -->|committed IDs| B
  B --> S
  G -->|HTTP batch| A[ASP.NET Core 10]
  A --> P[(PostgreSQL 17)]
  P -. projection .-> T[(TimescaleDB)]
  A -->|receipts| G
  G --> D[React + Three.js]
  G -. optional .-> M[FastAPI scoring]
  G -. metrics .-> O[Prometheus + Grafana]
  A -. traces .-> J[Jaeger]
```

The simulator and gateway run separate processes from a shared Go binary. Each cycle includes two conveyors, two arms, three motors, a compressor, packaging and cooling. The gateway commits to SQLite before issuing an application receipt. The cloud acknowledges IDs after the PostgreSQL transaction commits. A lost response can cause a replay. Unique IDs and payload checks make the business write idempotent under at-least-once delivery.

[Event contract](packages/contracts/telemetry.v1.json) · [Ordering, capacity and recovery](docs/architecture/README.md) · [Storage decision](docs/adr/001-storage.md)

## Explore

| View | What to try |
|---|---|
| Factory overview | Check live power, warnings and queue depth. |
| Machine explorer | Search, select a machine and inspect its recent temperature history without WebGL. |
| Digital twin | Orbit, use top and side camera presets, toggle projection and labels, reset or enter fullscreen. Use left and right arrows to select equipment and Escape to close details. |
| Edge synchronization | Compare accepted and acknowledged counts, gaps, rejections and duplicate receipts. |
| AI intelligence | Inspect the anomaly timeline, compare models and ask bounded read-only questions with event evidence links. |
| Resilience lab | Run all six scenarios with expected and observed outcomes, including an abrupt gateway restart and out-of-order delivery. Manual controls also pause MQTT intake and restart the worker. |
| Historical playback | Scrub a fixed snapshot of the last 900 cycles at 0.5× to 4×. |
| Observability | Inspect batch timing, acknowledgments, disk capacity, recent twin frame times and queue trends. |

The [Blender source](assets/models/build.py) rebuilds the original 40 × 24 m GLB with `blender -b --factory-startup -P assets/models/build.py`. Regenerate the images above with `node record.mjs` and `node screenshots.mjs` in `apps/dashboard`.

## Optional services

`make observe` adds live FastAPI scoring, Grafana, Prometheus and Jaeger. The read-only assistant routes supported questions to five fixed tools over local telemetry, with bounded machine and time arguments. It cannot execute user SQL or issue commands and needs no external model. Without the ML profile, the highest-score shortcut falls back to the highest temperature. The comparison table uses the [recorded synthetic evaluation](docs/ml/README.md).

The authenticated API listens on loopback port 5080. Use the same NEXUS_TOKEN for both processes. The default is public and intended only for this simulation.

```sh
curl -H "Authorization: Bearer ${NEXUS_TOKEN:-simulation-only}" http://127.0.0.1:5080/openapi/v1.json
curl -H "Authorization: Bearer ${NEXUS_TOKEN:-simulation-only}" http://127.0.0.1:5080/api/v1/synchronization/status
```

See the [runbook](docs/runbooks/deployment.md) for TimescaleDB, service URLs, stopping optional services, troubleshooting and the unapplied Azure Container Apps and Blob Storage template.

## Tests and measurements

The Docker demo needs no host SDK. For development install Go 1.27.4 with CGO, .NET 10, Node 24, Python 3, uv, Make and Docker. Testcontainers requires the active Docker socket. On OrbStack set DOCKER_HOST to the engine socket and TESTCONTAINERS_DOCKER_SOCKET_OVERRIDE to /var/run/docker.sock if detection fails.

| Command | Scope |
|---|---|
| `make test` | Go race and property tests, xUnit with disposable PostgreSQL, pytest, strict frontend build |
| `make e2e` | Chromium workflows, no WebGL, transport interruption, macOS navigation snapshot |
| `make simulate-outage`, `make restore` | Local 60-second outage or early restore |
| `make integration`, `make reconcile` | Restart, duplicate, partial receipt, out-of-order and ID checks |
| `make benchmark` | Generation and SQLite cycles with 10, 100 and 1,000 fixture machines |
| `make benchmark-pipeline` | Fresh isolated MQTT → SQLite → HTTP → PostgreSQL trials at 10, 100 and 1,000 machines; build the demo images first |
| `make replay` | k6 duplicate workload against the running demo |
| `make evaluate` | Regenerate chronological ML evaluation with seed 42 |
| `make local` | Minimal Go-only sandbox with two SQLite files and the original HTML view, on the same port |

One distributed trial drained 570 pending records in 18.73 seconds and verified all 8,260 IDs through its snapshot. The [benchmark notes](docs/benchmarks/README.md) separate local write throughput, API replay latency and recovery measurements.

## Limitations and next work

- Single simulated factory, fixed epoch and one writer. Raw ledgers grow until the operator retires the lab. Capacity pressure pauses the source. Permanent rejections require intervention.
- One shared bearer token and unauthenticated loopback demo controls. No production identity, multi-tenant authorization, TLS termination or high availability.
- The dashboard polls edge data. SignalR publishes cloud commits. The assistant is a deterministic question router, not a general language model. Playback covers 900 cycles. Maintenance records are explicitly synthetic fixtures cached at the edge for offline use.
- The model uses procedural materials and real-time shadows. Further work includes asset compression, baked lighting, level of detail, longer playback and frame profiling.
- The pipeline benchmark is a short local trial, not a capacity guarantee. Extended stress and disk-pressure tests, MQTT trace-context propagation, archival automation and real-world model validation remain open. No live industrial use is supported.

## Contributing

Open an issue describing the simulation and expected behavior. Include a regression test with changes to delivery semantics. Keep fixtures deterministic, credentials out of source, and every control isolated from real equipment. See [CONTRIBUTING.md](CONTRIBUTING.md).
