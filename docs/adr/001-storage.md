# 001 · Storage and delivery

**Accepted.** Keep MQTT for simulator transport, SQLite for the two local journals and PostgreSQL for global event identity. Use at-least-once delivery with idempotent writes. A successful response contains the subset of committed IDs. This design allows replay after a crash between database commit and local checkpoint.

PostgreSQL owns the unique ID ledger. TimescaleDB requires partition columns in unique indexes, so an optional trigger projects the measurements into a separate hypertable with a 30-day policy. Raw events remain available for deduplication, historical queries and reconciliation. The trade-off is duplicated storage and unbounded raw growth. Count, identity and retention tests are prerequisites to any archival change.

The simulator serializes cycles to keep recovery straightforward. Kafka, hosted AI services and a model registry server are unnecessary at the current scale. The included benchmark measures SQLite cycles only. Use separate end-to-end trials before changing worker counts.
