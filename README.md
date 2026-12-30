# NEXUS
**Intelligence at the edge. Reliability beyond the cloud.**

An open-source industrial digital twin experiment by Marsel Otska. This first release demonstrates durable buffering and replay with ten simulated machines. All readings and faults are synthetic. The application binds to loopback and has no equipment connectors.

## Try a failure

Install Go 1.27, a C compiler for CGO, and Make. Run `make demo` and open [Edge operations](http://127.0.0.1:8080). Select **Simulate 60s outage**. Watch pending events accumulate while the cloud count stays fixed. Stop the process with Ctrl+C and restart from the same directory to inspect the surviving queue. The deadline persists across restarts. Wait for automatic recovery or select **Restore link**.

From another terminal, `make simulate-outage` and `make restore` exercise the same controls. After recovery, `make reconcile` uses the SQLite CLI to list accepted IDs missing from the destination. An empty result means all IDs were present at the snapshot. A concurrent generation cycle can briefly appear as pending.

```mermaid
flowchart LR
  A[Seeded simulator] --> B[(Edge SQLite WAL)]
  B --> C{Link available?}
  C -->|No| D[Keep pending]
  C -->|Yes| E[Replay up to 40]
  E --> F[(Cloud SQLite stand-in)]
  F -->|Commit then acknowledge| B
  B --> G[Local dashboard]
```

## Delivery and tests

Each cycle commits all ten readings together. Seed 42 and the persisted sequence determine values. UTC timestamps reflect actual generation time. The sequence orders each machine within the demo epoch. Keep the two database files together because a fresh edge database reuses the demo epoch.

A crash between destination commit and local acknowledgment can cause replay. The destination primary key deduplicates stable IDs. This is at-least-once processing. Run `make test` to check offline persistence, database reopen, bounded recovery, simulated lost acknowledgments and reconciliation of all 70 expected IDs.

## Scope and next steps

The simulator, uploader and HTML dashboard share one Go process. Link loss pauses delivery locally. Both databases grow without retention. Disk errors can halt generation. The warning indicator uses a temperature threshold. No production deployment or real predictive maintenance is supported.

Next milestones include MQTT, a separate ASP.NET Core and PostgreSQL destination, React and 3D visualization, Python evaluation and observability. No benchmark results yet. Planned trials use 10, 100 and 1,000 machines with a fixed seed, warmup, a timed outage and full ID reconciliation. Record hardware, workload duration, latency percentiles, peak backlog and drain time.

Contributions are welcome via pull request. Include a regression test for changes to delivery behavior and keep all scenarios isolated from physical systems.

[MIT license](LICENSE)
