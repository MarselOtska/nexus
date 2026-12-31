# Data flow and failure boundaries

The only telemetry source is a seeded Go process. It shares a binary with the gateway so serialization, fixture generation and the local test harness use one implementation. Compose assigns separate roles, processes and SQLite volumes. The broker and database have no published ports. The dashboard and API bind to host loopback through a second network. Never attach physical devices or expose the demo credentials.

```mermaid
sequenceDiagram
    participant S as Simulator outbox
    participant M as Mosquitto
    participant G as Edge SQLite
    participant A as ASP.NET Core
    participant P as PostgreSQL
    S->>M: QoS 1, ten samples
    M->>G: Deliver synthetic cycle
    G->>G: Validate and commit WAL
    G-->>M: PUBACK and application receipt
    M-->>S: Cycle number
    S->>S: Mark cycle delivered
    loop Link unavailable
        G->>G: Continue recording cycles
    end
    G->>A: POST up to 40 pending samples
    A->>P: Transaction with identity checks
    P-->>A: COMMIT
    A-->>G: Accepted IDs, rejected indices and duplicates
    G->>G: Commit per-ID acknowledgments
```

## Invariants

* Every accepted cycle has all ten machine identities. The simulator retains one unconfirmed cycle and republishes until it receives an application receipt. Transport acknowledgment alone cannot release the source outbox. A lost receipt may cause a duplicate.
* The gateway validates v1, commits each accepted cycle with SQLite WAL and synchronous FULL, then acknowledges. Invalid or capacity-blocked envelopes receive transport disposition only. Capacity pressure leaves the cycle pending at the source. The default 100,000-event pending limit is configurable with MAX_PENDING. Below 64 MiB free, intake stops accepting new cycles. There is no automatic deletion of accepted rows. Check available disk regularly.
* One upload worker drains the oldest pending samples first at up to 40 per iteration. A network error backs off to 15 seconds plus up to 499 ms jitter. New events wait behind the backlog. At the demo rate the worker has spare capacity. There is no general fairness guarantee under sustained overload.
* Identity comes from epoch, machine and positive sequence. A valid replay must match stored JSON. Conflicting content is rejected. Local checkpoints are per-ID flags, so a partial response leaves unacknowledged IDs pending. Repeated permanent errors require operator attention and can block the queue.
* The cloud serializes small write batches with a transaction-scoped advisory lock to keep ordinal pagination consistent across concurrent commits. PostgreSQL ordinals can have holes. Use the last returned cursor, never increment it yourself. Within a machine and epoch, sequence defines order. UTC timestamps label observations and time windows only. Late events can fill gaps. The API reports max(sequence) minus distinct stored count, assuming streams start at one.
* The generated count on the dashboard is derived from complete cycles seen by the edge. A cycle still waiting in the simulator is invisible. Duplicate, retry and worker counters reset with the process. Acknowledged means the local ledger has a positive destination receipt. It may temporarily undercount the destination after an interrupted response.
* A fixed demo epoch enables deterministic replay. Keep the simulator, edge and database volumes together. Reset only a disposable project as a unit. Independent replicas and multiple factories require distinct epochs and per-stream lifecycle management.

## Read paths

The dashboard polls local status every second and the last 180 cycles every four seconds. The API also supports SignalR notifications at /live. The local view remains available when the ingestion process stops. Offline rules evaluate temperature at the source. Optional FastAPI scoring uses the latest 61 cycles via the gateway. All measurements are synthetic.

The JSON schema in packages/contracts describes the wire shape. Both runtimes additionally verify ID construction and allowed status combinations. Versions other than 1 are rejected. Adding optional fields is compatible. Changes in meaning need a new version.

## Maintenance, experiments and diagnostics

Maintenance fixtures are seeded in PostgreSQL with explicit `Simulated:` notes. The gateway copies them into its SQLite `cache` table after a successful connection. A cache replacement is a single committed statement; reads can continue through an outage or process restart. The UI shows the fetch time and source. These records are descriptive only and never control equipment.

The outage deadline and run log persist in SQLite. Scenario B deliberately exits the gateway without cleanup; Compose restarts it from the committed ledger. Scenario results live in browser memory and survive page navigation, but not a reload. Process-local duplicate counts, reorder counters and the latest 256 upload timings reset after restart. The private HTTP mux prevents tracing dependencies' global debug handlers from being exposed.

`GET /reconcile` compares per-machine acknowledged counts and cloud sequence gaps. It is a lightweight consistency check, not an event-ID proof. `make reconcile`, the integration test and the isolated pipeline benchmark compare actual IDs. A pending queue can coexist with a successful count check; the scenario runner waits for the queue to settle before reporting recovery.

Playback captures up to 900 complete cycles once per visit. Live charts continue using 180 cycles. The assistant executes five fixed read-only functions with bounded arguments and returns event IDs and timestamps; question text is never interpolated into SQL. Maintenance and reconciliation honor the simulated cloud outage.

The optional tracing profile exports MQTT receive spans and HTTP upload spans. W3C trace context connects edge uploads to API request/storage spans. MQTT receive spans are separate traces; no end-to-end MQTT context propagation is claimed. PostgreSQL's `received` timestamp records insertion just before commit, not a durable acknowledgment time. Older rows retain null values.

## Isolated scale trials

The benchmark creates a unique Compose project and fresh volumes for each machine count, then removes only that project's resources in a `finally` block. `FLEET_SIZE` selects synthetic `fixture-0000` identities; the API accepts them only with `ALLOW_FIXTURES=true`. The demo's ten-machine allowlist and v1 identity scheme stay unchanged. `UPLOAD_BATCH=100` and `UPLOAD_INTERVAL_MS=20` provide benchmark upload capacity; normal defaults remain 40 and 1000 ms. The same seed, source outbox, broker, edge ledger and database transaction path are exercised.
