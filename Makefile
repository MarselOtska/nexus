.PHONY: demo local test test-go test-python test-dotnet e2e integration benchmark simulate-outage restore reconcile observe evaluate replay
demo:
	docker compose up --build -d
local:
	go run ./apps/edge-gateway
test: test-go test-dotnet test-python
	cd apps/dashboard && npm ci && npm run build
test-go:
	go test -race ./...
	go vet ./...
test-dotnet:
	dotnet test tests/Operations.Tests
.venv/bin/pytest: apps/anomaly-service/requirements.txt
	uv venv --allow-existing --python 3.12 .venv
	uv pip install -r $<
test-python: .venv/bin/pytest
	.venv/bin/pytest -q apps/anomaly-service
evaluate: .venv/bin/pytest
	.venv/bin/python apps/anomaly-service/model.py > apps/dashboard/public/evaluation.json
e2e:
	cd apps/dashboard && npm ci && npx playwright install chromium && npm test -- --workers=1
integration:
	python3 tests/integration/recovery.py
benchmark:
	go test ./apps/edge-gateway -run '^$$' -bench BenchmarkEdge -benchtime=100x -benchmem
simulate-outage:
	curl -fsS -X POST http://127.0.0.1:8080/outage
restore:
	curl -fsS -X POST http://127.0.0.1:8080/restore
reconcile:
	python3 scripts/reconcile.py
observe:
	docker compose -f docker-compose.yml -f compose.observe.yml --profile ml up --build -d
replay:
	docker run --rm --network container:$$(docker compose ps -q api) -e IN_API=1 -e NEXUS_TOKEN -i grafana/k6:1.4.2 run - <tests/performance/replay.js

.PHONY: benchmark-pipeline
benchmark-pipeline:
	python3 tests/performance/pipeline.py
