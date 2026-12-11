.PHONY: quality-gate check test-go fuzz test-docker hooks

quality-gate:
	./scripts/quality-gate.sh

check: quality-gate

test-go:
	SKIP_DOCKER=1 ./scripts/quality-gate.sh

fuzz:
	FUZZ_SECONDS=10s SKIP_DOCKER=1 ./scripts/quality-gate.sh

test-docker:
	docker compose -f docker-compose.test.yml down -v --remove-orphans || true
	docker compose -f docker-compose.test.yml build
	docker compose -f docker-compose.test.yml run --rm tester
	docker compose -f docker-compose.test.yml down -v --remove-orphans

hooks:
	git config core.hooksPath .githooks
	@echo "Installed .githooks (pre-push runs Go static + race + coverage + fuzz gate)."
