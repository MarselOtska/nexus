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

## Distributed checks

The running simulator emits a ten-event cycle about once per second. The upload worker takes up to 40 rows per iteration. The outage test starts against a running stack after waiting for an empty queue. It pauses uploads for 60 seconds, restarts the gateway and broker, sends two out-of-order samples directly to the API, verifies duplicate and partial receipts, waits for recovery, and checks every expected ID through the edge snapshot. Reconciliation time is excluded from drain duration. Polling resolution is 250 ms.

| Trial | Pending when recovery observed | Time to first empty queue | IDs checked |
|---|---:|---:|---:|
|1|590|19.96 s|1,090|
|2|570|18.73 s|8,260|

The second test reused the growing local ledger. ID totals include earlier traffic. Neither run assumes an exact 600-event backlog. Broker downtime and scheduler timing affect generation.

`make replay` ran k6 1.4.2 with two virtual users, ten existing events per batch, 200 ms between requests and 15 seconds of traffic. No explicit warmup. All 135 replay checks succeeded. Across 136 HTTP requests including the setup read, median latency was 13.12 ms and p95 was 63.8 ms. This measures a duplicate-heavy workload.

[PostgreSQL query plan](query-plan.txt) captures one index scan of the most recent 60 motor-002 events. On a separate TimescaleDB 2.32.3 container the projection and both time-bucket sample totals matched all 7,512 source rows. This count check does not compare aggregation speeds.

Still needed for capacity planning are repeated trials, controlled load ramps across the complete pipeline, CPU and peak memory profiles, frame time percentiles, and extended disk pressure tests.
