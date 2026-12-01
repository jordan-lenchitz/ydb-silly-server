.PHONY: install-ydb test test-mumps bench bench-http bench-grefs bench-grefs-durable bench-grefs-max bench-grefs-go bench-grefs-compare run mumps-xexe mumps-zsrv docker-build docker-push docker-up docker-down

PLATFORM ?= linux/$(shell uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')

YDB_ENV = YDB_DIST=$$(find /usr/local/lib/yottadb /opt/yottadb -name ydb_env_set -exec dirname {} \; 2>/dev/null | head -n 1); \
	export ydb_chset=UTF-8; \
	export ydb_dir=$${ydb_dir:-$(PWD)/ydb-data}; \
	mkdir -p "$$ydb_dir"; \
	. "$$YDB_DIST/ydb_env_set"; \
	export ydb_routines="$(PWD)/mumps $$ydb_routines"; \
	export PKG_CONFIG_PATH="$$YDB_DIST:/usr/local/lib/pkgconfig:/usr/share/pkgconfig"

install-ydb:
	apt-get update && apt-get install -y --no-install-recommends file binutils libelf-dev libicu-dev libncurses-dev nano wget ca-certificates gcc libc6-dev make pkg-config
	mkdir -p /tmp/tmp && cd /tmp/tmp && wget -q https://download.yottadb.com/ydbinstall.sh && chmod +x ydbinstall.sh && ./ydbinstall.sh --utf8 default --verbose

test-mumps:
	@$(YDB_ENV); "$$ydb_dist/yottadb" -run ^ZTEST

test:
	@$(YDB_ENV); cd go && go test -v -race ./...

bench:
	@$(YDB_ENV); cd go && go test -bench=. -benchmem ./...

bench-grefs:
	@./scripts/bench-grefs.sh --fresh --profile baseline --out bench-results/baseline.json

bench-grefs-durable:
	@./scripts/bench-grefs.sh --fresh --profile durable --pin --modes mix_rw,mix_rw_1sub,mix_rw_1sub_seq,mix_rw_1sub_tp,mix_80r20w,mix_80r20w_1sub,read_get,read_get_1sub,read_get_1sub_seq,read_order,read_order_1sub,write_set,write_set_1sub,write_incr --out bench-results/durable.json

bench-grefs-max:
	@./scripts/bench-grefs.sh --fresh --profile max --pin --modes mix_rw,mix_rw_1sub,mix_rw_1sub_seq,mix_rw_1sub_tp,mix_80r20w,mix_80r20w_1sub,read_get,read_get_1sub,read_get_1sub_seq,read_order,read_order_1sub,write_set,write_set_1sub,write_incr --out bench-results/max.json

bench-grefs-compare:
	@python3 ./scripts/compare-grefs.py bench-results/baseline.json bench-results/durable.json "Durable (8-Region BG + NOBI)"
	@echo ""
	@python3 ./scripts/compare-grefs.py bench-results/baseline.json bench-results/max.json "Max-Velocity (8-Region MM + tmpfs + M)"

bench-grefs-go:
	@$(YDB_ENV); cd go && go test -run='^$$' -bench='^BenchmarkGoGREFS_' -benchtime=2s -benchmem ./...

bench-http:
	@$(YDB_ENV); cd go && go test -run='^$$' -bench='^BenchmarkHTTP_' -benchtime=2s -benchmem ./...

run:
	@$(YDB_ENV); cd go && go run .

mumps-xexe:
	@$(YDB_ENV); "$$ydb_dist/yottadb" -run ^XEXE

mumps-zsrv:
	@$(YDB_ENV); "$$ydb_dist/yottadb" -run ^ZSRV

docker-build:
	docker build --platform $(PLATFORM) -t ydb-silly-server:latest -t ghcr.io/jordan-lenchitz/ydb-silly-server:latest .

docker-push: docker-build
	docker push ghcr.io/jordan-lenchitz/ydb-silly-server:latest

docker-up:
	docker compose up --build -d

docker-down:
	docker compose down
