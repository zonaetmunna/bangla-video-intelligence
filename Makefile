# Common commands. Each part can also be run from its own folder.
INF_PY := services/inference/.venv/bin
EVAL_PY := evals/.venv/bin

.PHONY: test test-contracts test-go test-inference test-evals test-web lint sqlc up up-app down

test: test-contracts test-go test-inference test-evals test-web

test-contracts:
	$(INF_PY)/pytest -q contracts

test-go:
	cd api && go vet ./... && go test ./...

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

sqlc:
	cd api && sqlc generate

up:            ## Postgres, Redis, MinIO only
	docker compose up -d

up-app:        ## + api, worker, web (builds images)
	docker compose --profile app up -d --build

down:
	docker compose --profile app --profile inference --profile tools down
