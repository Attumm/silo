.PHONY: build build-desktop quality-gate check test-go fuzz bench profile test-docker test-artifacts release-dry-run docs view-docs hooks bump

build:
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o silo ./cmd/silo

build-desktop:
	@if [ "$$(uname -s)" = "Darwin" ]; then \
		MACOSX_DEPLOYMENT_TARGET=11.0 CGO_CFLAGS="-mmacosx-version-min=11.0" CGO_LDFLAGS="-mmacosx-version-min=11.0" go build -trimpath -ldflags="-s -w" -o silo-desktop ./cmd/silo-desktop; \
	else \
		go build -trimpath -ldflags="-s -w" -o silo-desktop ./cmd/silo-desktop; \
	fi

quality-gate:
	./scripts/quality-gate.sh

check: quality-gate

test-go:
	SKIP_DOCKER=1 ./scripts/quality-gate.sh

fuzz:
	FUZZ_SECONDS=10s SKIP_DOCKER=1 ./scripts/quality-gate.sh

bench:
	go test -run="^$$" -bench="^BenchmarkCacheDecoupled_" -benchmem ./internal/server

profile:
	go test -run="^$$" -bench="^BenchmarkCacheDecoupled_" -benchmem -o /tmp/silo-bench.test -cpuprofile=/tmp/silo-cpu.pprof -memprofile=/tmp/silo-mem.pprof ./internal/server
	go tool pprof -top -nodecount=15 /tmp/silo-cpu.pprof
	go tool pprof -alloc_space -top -nodecount=15 /tmp/silo-mem.pprof
	rm -f /tmp/silo-bench.test

test-docker:
	docker compose -f docker-compose.test.yml down -v --remove-orphans || true
	docker compose -f docker-compose.test.yml build
	docker compose -f docker-compose.test.yml run --rm tester
	docker compose -f docker-compose.test.yml down -v --remove-orphans

test-artifacts:
	python3 scripts/e2e_artifacts.py

release-dry-run:
	./scripts/build_release.sh "$$(tr -d '[:space:]' < VERSION)-pre"

docs:
	./scripts/build_docs.sh

view-docs:
	./scripts/view_docs.sh

hooks:
	git config core.hooksPath .githooks
	@echo "Installed .githooks (pre-push runs Go static + race + zero-syscall Cache + coverage + fuzz + bench/pprof gate)."

bump:
	@test -n "$(V)" || (echo "Usage: make bump V=X.Y.Z" >&2; exit 1)
	@printf '%s\n' "$(V)" | tee VERSION internal/config/VERSION >/dev/null
	@echo "Bumped VERSION and internal/config/VERSION to $(V)"
