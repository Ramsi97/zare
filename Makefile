TEST_DB    ?= postgres://postgres:zare@localhost:55432/zare?sslmode=disable
TEST_REDIS ?= redis://localhost:56379/0

.PHONY: build test test-integration test-deps test-deps-down lint test-live web-build

build:
	go build -o bin/ ./cmd/...

test:
	go test -race ./...

# Starts throwaway Postgres and Redis containers on spare ports.
test-deps:
	docker run -d --rm --name zare-test-pg -e POSTGRES_PASSWORD=zare -e POSTGRES_DB=zare -p 55432:5432 postgres:17-alpine
	docker run -d --rm --name zare-test-redis -p 56379:6379 redis:7-alpine

test-deps-down:
	docker rm -f zare-test-pg zare-test-redis

test-integration:
	ZARE_TEST_DATABASE_URL="$(TEST_DB)" ZARE_TEST_REDIS_URL="$(TEST_REDIS)" go test -race -count=1 ./...

lint:
	gofmt -l . | (! grep .)
	go vet ./...

# Calls the real Groq API with sample posts (uses free-tier quota).
# Needs GROQ_API_KEY in .env.
test-live:
	set -a; . ./.env; set +a; ZARE_LIVE_GROQ=1 go test -run Live -v -count=1 -timeout 10m ./internal/classify/

# Type-checks and builds the website.
web-build:
	cd web && npm ci --no-audit --no-fund && npm run build
