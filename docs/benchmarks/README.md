# Measurements

These are single local trials on an Apple M4 running macOS arm64 with Go 1.27.4 and Docker through OrbStack. Other builds and services were active. The trials establish reproducible checks, not capacity guarantees.

## Edge microbenchmark

Run `make benchmark`. Each subtest creates a fresh disk-backed SQLite database in WAL mode with synchronous FULL. Five synthetic cycles warm the database. The timed section generates 100 cycles as fast as possible, with one transaction per cycle and a deterministic seed. Latency covers generation, JSON serialization, insert and commit for a full cycle. The test scales fixture IDs, outside the live ten-machine allowlist.

| Machines | Events/s | Cycle p50 | p95 | p99 |
|---:|---:|---:|---:|---:|
|10|32,811|0.244 ms|0.600 ms|0.818 ms|
|100|46,845|1.400 ms|3.747 ms|4.665 ms|
|1,000|26,269|31.755 ms|79.767 ms|91.950 ms|

[Raw Go results](edge.txt) include allocation counts. This trial preceded the addition of the cycle index and deterministic spike floor. Re-run before comparing code revisions. It excludes MQTT, HTTP, PostgreSQL and rendering.

## Complete pipeline

`make benchmark-pipeline` sends seeded synthetic telemetry through MQTT, the SQLite ledger, HTTP and PostgreSQL. Each machine count gets a new Compose project with empty volumes, which the script removes afterwards. Build the images with `make demo` first.

- **Host:** Apple M4 (10 cores, 16 GB), macOS arm64, Docker 29.8.2 through OrbStack with 7.8 GiB for containers.
- **Dataset:** seed 42, one event per machine per cycle, about one cycle per second.
- **Settings:** `UPLOAD_BATCH=100` and `UPLOAD_INTERVAL_MS=20`. The demo defaults are 40 and 1000 ms.
- **Duration:** 10 s warmup, then about 31 s measured. One trial per size.
- **Latency:** from the source timestamp to the PostgreSQL insert, just before commit. All containers share one VM clock.

| Machines | Accepted events/s | Ingestion p50 | p95 | p99 | Pending at end | IDs reconciled |
|---:|---:|---:|---:|---:|---:|---:|
|10|9.7|21.0 ms|39.3 ms|72.2 ms|0|420|
|100|97.0|24.8 ms|38.2 ms|42.5 ms|0|4,200|
|1,000|968.9|238.7 ms|415.0 ms|467.9 ms|900|43,000|

At 1,000 machines the last cycle was still uploading when measurement ended. The queue then drained, and every trial finished with identical edge and PostgreSQL IDs. A cycle of 1,000 events needs ten uploads, which accounts for the higher latency at that size.

Mean CPU (100% is one core) and highest sampled memory, from eight `docker stats` samples per trial:

| Machines | Gateway | API | PostgreSQL | Simulator | Broker |
|---:|---:|---:|---:|---:|---:|
|10|1.4%, 9.6 MiB|1.4%, 44.7 MiB|2.0%, 23.7 MiB|0.3%, 8.4 MiB|0.1%, 2.5 MiB|
|100|1.7%, 11.7 MiB|2.1%, 58.7 MiB|3.4%, 28.6 MiB|0.8%, 11.5 MiB|0.1%, 2.5 MiB|
|1,000|6.9%, 12.7 MiB|9.8%, 52.0 MiB|10.8%, 57.0 MiB|3.6%, 15.5 MiB|0.1%, 2.0 MiB|

[Raw results](pipeline.json) include every resource sample and the source revision. The working tree had uncommitted changes at the time, and the `/status` count query was simplified afterwards.

The source rate is fixed, so these figures show latency under a steady load, not maximum throughput. Sparse sampling can miss short CPU and memory peaks. Other software was running on the host.

## Distributed checks

The running simulator emits a ten-event cycle about once per second. The upload worker takes up to 40 rows per iteration. The outage test starts against a running stack after waiting for an empty queue. It pauses uploads for 60 seconds, restarts the gateway and broker, sends two out-of-order samples directly to the API, verifies duplicate and partial receipts, waits for recovery, and checks every expected ID through the edge snapshot. Reconciliation time is excluded from drain duration. Polling resolution is 250 ms.

| Trial | Pending when recovery observed | Time to first empty queue | IDs checked |
|---|---:|---:|---:|
|1|590|19.96 s|1,090|
|2|570|18.73 s|8,260|

The second test reused the growing local ledger. ID totals include earlier traffic. Neither run assumes an exact 600-event backlog. Broker downtime and scheduler timing affect generation.

`make replay` ran k6 1.4.2 with two virtual users, ten existing events per batch, 200 ms between requests and 15 seconds of traffic. No explicit warmup. All 135 replay checks succeeded. Across 136 HTTP requests including the setup read, median latency was 13.12 ms and p95 was 63.8 ms. This measures a duplicate-heavy workload.

[PostgreSQL query plan](query-plan.txt) captures one index scan of the most recent 60 motor-002 events. On a separate TimescaleDB 2.32.3 container the projection and both time-bucket sample totals matched all 7,512 source rows. This count check does not compare aggregation speeds.

Capacity planning still needs repeated trials, load ramps up to saturation, continuous CPU and memory profiles, frame time percentiles and extended disk pressure tests.
