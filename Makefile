include .env
.PHONY: up down restart build run test sqlc lint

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

build:
	@echo "Building the Go application..."
	cd app/api && go build -o bin/logstorm ./cmd/server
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