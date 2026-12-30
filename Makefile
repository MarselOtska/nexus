.PHONY: demo test simulate-outage restore reconcile
demo:
	go run ./apps/edge-gateway
test:
	go test ./...
simulate-outage:
	curl -fsS -X POST http://127.0.0.1:8080/outage
restore:
	curl -fsS -X POST http://127.0.0.1:8080/restore
reconcile:
	sqlite3 edge.db "ATTACH 'cloud.db' AS cloud; SELECT id FROM main.events EXCEPT SELECT id FROM cloud.events;"
