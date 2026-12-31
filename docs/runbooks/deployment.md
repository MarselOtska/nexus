# Running and stopping NEXUS

## Local stack

Use Docker Compose v2 with Linux containers. Build from the repository root. Host ports 8080 and 5080 must be free. If Docker reports a missing builder socket, select a running context and its matching builder with `docker context ls` and `docker buildx ls`. Check `docker compose ps` and `docker compose logs --tail 50 gateway api broker` if no readings appear. The first cycle may take several seconds.

```sh
docker compose up --build -d
make simulate-outage
docker compose restart gateway
make restore
# Once the queue drains
make reconcile
```

For the optional ML service and operational dashboards use `make observe`. Open Grafana at http://127.0.0.1:3000/d/nexus, Prometheus at http://127.0.0.1:9090 and Jaeger at http://127.0.0.1:16686. Select nexus-api or nexus-gateway in Jaeger. Edge HTTP upload spans propagate trace context into API requests; MQTT receive spans are separate. The metrics endpoint is http://127.0.0.1:8080/metrics. API spans cover requests, storage and SignalR. Prometheus scrapes every five seconds. Use `docker compose -f docker-compose.yml -f compose.observe.yml --profile ml down` to stop everything while preserving named volumes.

Run the integration test and browser resilience scenarios sequentially: both deliberately alter the same local factory. `make benchmark-pipeline` uses separate projects, dynamically assigned loopback ports and fresh disposable volumes, so it does not reset the demo. It requires the `nexus-api` and `nexus-gateway` images produced by `make demo`.

On hosts with a stale Buildx selection, a command-scoped override avoids changing global Docker settings. For OrbStack, use `DOCKER_HOST=unix://$HOME/.orbstack/run/docker.sock BUILDX_BUILDER=default docker compose up --build -d` after confirming that socket is the running engine.

If the queue stalls, inspect pending count, rejection attempts and free disk space. Restore connectivity, check the API token on both services and inspect logs before restarting. Never delete an unacknowledged volume. API events are immutable. Resolve mismatched epochs or conflicting payloads from backup. The gateway retries unacknowledged items.

## Optional TimescaleDB

Start a fresh project after stopping the default one. Keep using the same project and both files for subsequent operations. Do not mix its database with an existing simulator volume.

```sh
docker compose -p nexus-ts -f docker-compose.yml -f compose.timescale.yml up -d --build
# Wait for the API to initialize the ledger and the first samples to appear.
docker compose -p nexus-ts -f docker-compose.yml -f compose.timescale.yml exec -T db psql -U postgres nexus < infrastructure/docker/timescale.sql
docker compose -p nexus-ts -f docker-compose.yml -f compose.timescale.yml exec -T db psql -U postgres nexus -c 'SELECT * FROM minute_samples ORDER BY bucket DESC LIMIT 10'
```

Only the analytics hypertable has a retention policy. The database and both SQLite journals otherwise grow. Monitor storage. TimescaleDB is an optional dependency with separate licensing.

## Azure template

The template provisions an internal Container App for the API, an environment and private blob container for future synthetic exports. It assumes a dedicated reachable PostgreSQL instance and a public image pinned by digest. It does not host the simulator or connect to a real plant. No resources are provisioned by CI. The template was validated with OpenTofu and AzureRM 4.81.0. It has not been applied.

1. Authenticate to a disposable Azure subscription and set ARM_SUBSCRIPTION_ID. Set up encrypted, access-controlled state before using secrets.
2. Build the image from apps/operations-api and publish it to your own registry. Set TF_VAR_image to its immutable digest reference and TF_VAR_prefix to a globally unique lowercase name. Use secret environment variables TF_VAR_database for the TLS PostgreSQL connection string and TF_VAR_token for a random bearer token of at least 32 characters.
3. In infrastructure/terraform run `tofu init`, `tofu validate` and `tofu plan`. Review estimated costs, resource names, private ingress and the database firewall. The template stores secrets in state.
4. Only after explicit cost approval, run `tofu apply`. Test /health/ready from within the same Container Apps environment. Use `tofu destroy` to retire the disposable resources after preserving any desired data.
