.PHONY: quality-gate check test-go fuzz bench profile test-docker hooks

quality-gate:
	./scripts/quality-gate.sh

check: quality-gate

test-go:
	SKIP_DOCKER=1 ./scripts/quality-gate.sh

fuzz:
	FUZZ_SECONDS=10s SKIP_DOCKER=1 ./scripts/quality-gate.sh

bench:
	go test -run="^$$" -bench="^BenchmarkCacheDecoupled_" -benchmem .

profile:
	go test -run="^$$" -bench="^BenchmarkCacheDecoupled_" -benchmem -o /tmp/silo-bench.test -cpuprofile=/tmp/silo-cpu.pprof -memprofile=/tmp/silo-mem.pprof .
	go tool pprof -top -nodecount=15 /tmp/silo-cpu.pprof
	go tool pprof -alloc_space -top -nodecount=15 /tmp/silo-mem.pprof
	rm -f /tmp/silo-bench.test

test-docker:
	docker compose -f docker-compose.test.yml down -v --remove-orphans || true
	docker compose -f docker-compose.test.yml build
	docker compose -f docker-compose.test.yml run --rm tester
	docker compose -f docker-compose.test.yml down -v --remove-orphans

hooks:
	git config core.hooksPath .githooks
	@echo "Installed .githooks (pre-push runs Go static + race + zero-syscall Cache + coverage + fuzz + bench/pprof gate)."
