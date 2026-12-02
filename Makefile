# Common commands. Each part can also be run from its own folder.
INF_PY := services/inference/.venv/bin
EVAL_PY := evals/.venv/bin

.PHONY: test test-contracts test-go test-go-integration test-inference test-evals test-web lint sqlc up up-app down smoke check-demo

test: test-contracts test-go test-inference test-evals test-web

test-contracts:
	$(INF_PY)/pytest -q contracts

test-go:
	cd api && go vet ./... && go test ./...

test-go-integration:   ## needs Docker: starts Postgres (pgvector) first
	docker compose up -d postgres
	cd api && go test -tags integration -count=1 ./internal/store/

test-inference:
	cd services/inference && .venv/bin/pytest -q

test-evals:
	cd evals && .venv/bin/pytest -q

test-web:
	cd web && pnpm test

lint:
	cd contracts && ../$(INF_PY)/ruff check . && ../$(INF_PY)/ruff format --check .
	cd services/inference && .venv/bin/ruff check . && .venv/bin/ruff format --check .
	cd evals && .venv/bin/ruff check . && .venv/bin/ruff format --check .
	cd web && pnpm lint
	$(INF_PY)/ruff check scripts && $(INF_PY)/ruff format --check scripts

smoke:         ## end-to-end run with fake models (no Docker, no network, no big models)
	bash scripts/smoke.sh

check-demo:    ## check web/public/demo against the contracts
	$(INF_PY)/python scripts/check_bundle.py web/public/demo

sqlc:
	cd api && sqlc generate

up:            ## Postgres, Redis, MinIO only
	docker compose up -d

up-app:        ## + api, worker, web (builds images)
	docker compose --profile app up -d --build

down:
	docker compose --profile app --profile inference --profile tools down
