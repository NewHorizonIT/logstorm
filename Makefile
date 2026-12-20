include .env

DB_URL := $(patsubst "%",%,$(DB_URL))
CH_DB_URL := $(patsubst "%",%,$(CH_DB_URL))
.PHONY: up down restart build run test sqlc lint \
        staging-up staging-down staging-logs \
        staging-k6-smoke staging-k6-load staging-k6-stress staging-k6-ingest staging-k6-spike staging-test

MIGRATION_DIR ?= app/api/migrations
CH_MIGRATION_DIR ?= app/api/migrations/clickhouse

up:
	docker-compose up -d

down:
	docker-compose down

restart:
	docker-compose down
	docker-compose up -d

# Go related targets
sqlc:
	@echo "Generating sqlc code..."
	cd app/api && sqlc generate

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

build:
	@echo "Building the Go application (version $(VERSION))..."
	cd app/api && go build -ldflags "-X github.com/logstorm/api/internal/config.Version=$(VERSION)" -o bin/logstorm ./cmd/server
	@echo "Build completed successfully."

run: build
	@echo "Running the Go application..."
	cd app/api && ./bin/logstorm

test:
	@echo "Running tests..."
	cd app/api && go test -race ./... -v

# Migrations related targets
migrate-up:
	@echo "Running PostgreSQL migrations up..."
	migrate -path $(MIGRATION_DIR) -database "$(DB_URL)" up
	@echo "Running ClickHouse migrations up..."
	migrate -path $(CH_MIGRATION_DIR) -database "$(CH_DB_URL)" up
	@echo "All migrations applied."


migrate-down:
	@echo "Running PostgreSQL migrations down..."
	migrate -path $(MIGRATION_DIR) -database "$(DB_URL)" down
	@echo "Running ClickHouse migrations down..."
	migrate -path $(CH_MIGRATION_DIR) -database "$(CH_DB_URL)" down


migrate-create:
	@echo "Creating a new migration..."
	migrate create \
	-ext sql \
	-dir $(MIGRATION_DIR) \
	-seq \
	$(name)


migrate-version:
	@echo "Getting the current migration version..."
	migrate \
	-path $(MIGRATION_DIR) \
	-database "$(DB_URL)" \
	version

lint:
	@cd app/api && golangci-lint run ./...

run-fe:
	@echo "Running Frontend..."
	cd app/web && npm run dev

# =============================================================================
# Staging / k6 load test
# =============================================================================
# Spin up a fully isolated staging stack (separate ports + volumes).
# Teardown with -v removes all staging volumes so data doesn't leak between runs.

staging-up:
	@echo "Starting staging stack (this builds the API image)..."
	docker-compose -f docker-compose.staging.yml up -d --build --wait

staging-down:
	@echo "Tearing down staging stack and removing volumes..."
	docker-compose -f docker-compose.staging.yml down -v --remove-orphans

staging-logs:
	docker-compose -f docker-compose.staging.yml logs -f staging-api

staging-k6-smoke:
	k6 run -e BASE_URL=http://localhost:8090/api/v1 k6/scripts/smoke.js

staging-k6-load:
	k6 run -e BASE_URL=http://localhost:8090/api/v1 k6/scripts/journey.js

staging-k6-stress:
	k6 run -e BASE_URL=http://localhost:8090/api/v1 k6/scripts/ingestion-stress.js

staging-k6-ingest:
	k6 run -e BASE_URL=http://localhost:8090/api/v1 k6/scripts/ingestion-single.js

staging-k6-spike:
	k6 run -e BASE_URL=http://localhost:8090/api/v1 k6/scripts/spike.js

# Full cycle: spin up → load test → tear down.
staging-test: staging-up staging-k6-load staging-down