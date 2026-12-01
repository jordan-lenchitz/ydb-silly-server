# grefs/s benchmarking & maxxing

- `^ZBENCH` measures kernel-verified GREFS/s (global references per second = reads + writes summed via `ZSHOW "G"`)
- `make bench-grefs` runs the baseline (1 database region, BG access, before-image journaling, UTF-8)
- `make bench-grefs-durable` runs the durable profile (8 sharded regions, BG access, no-before-image journaling, `mutex_slots=4096`)
- `make bench-grefs-max` runs the max-velocity profile (8 sharded regions, MM access in `/dev/shm` tmpfs, journaling off, M charset)
- `make bench-grefs-go` runs Go benchmarks (yottadb/v2, direct CGo `ydb_get_st`/`ydb_set_st`, and MUMPS call-ins) and `make bench-grefs-compare` diffs results against baseline
- `make bench-http` runs HTTP route benchmarks (`go/http_bench_test.go`, in-process Gin handlers and loopback HTTP/1.1 keep-alive)

## optimizations
- `mumps/ZBENCH.m` & `scripts/bench-grefs.sh`: per-worker region sharding (`^ZB1..8`), tight GDE geometry (`key_size=32`, `record_size=64`, `allocation=8192`, `extension=0`, 4KB page-aligned blocks), naked global refs `^(K)`, 16x unrolled loops, micro-batched TP (`TS`/`TC`), and `libzbench.so` shared routine caching
- `go/db.go`, `go/ydb_fast.go` & `go/main.go`: lock-free `atomic.Bool` hot path, persistent worker pooling, direct CGo `ydb_get_st`/`ydb_set_st`/`ydb_delete_st`/`ydb_data_st` wired into `GetGlobal`/`SetGlobal`/`KillGlobal`/`GlobalExists` and `/api/global/:name`, pre-resolved leaf `Node` tables, zero-alloc `FastCursor` (`0 B/op, 0 allocs/op`), and multi-process Go workers pinned to `REG1..8` to bypass `libyottadb.so`'s intra-process lock

## peak results in `bench-results/max.json` (4-vCPU Xeon @ 2.20GHz, YottaDB r2.06)
- 10.52M GREFS/s — sequential direct reads (`read_get_1sub_seq`, 8 workers)
- 7.85M GREFS/s — sequential `$ORDER` scan (`read_order_1sub`, 8 workers)
- 7.68M GREFS/s — sequential 50/50 read+write (`mix_rw_1sub_seq`, 4 workers)
- 4.25M GREFS/s — multi-process Go direct CGo batch (`direct_batch_rw_seq`, 4 processes)
- 4.24M GREFS/s — TP-batched scattered 50/50 read+write (`mix_rw_1sub_tp`, 4 workers, 0.00% crit contention)
- 3.16M GREFS/s — multi-process Go 1-sub call-in batch (`callin_batch_rw`, 4 processes)
- 2.04M GREFS/s — single-process Go direct CGo batch (`BenchmarkGoGREFS_DirectCGo_Batch1000_Seq`, 0 allocs/op)
- 1.31M GREFS/s — single-process Go parallel call-in batch (`BenchmarkGoGREFS_CallIn_Batch1000_Parallel`)

## peak durable results in `bench-results/durable.json` (4-vCPU Xeon @ 2.20GHz, YottaDB r2.06)
- 8.60M GREFS/s — sequential `$GET` reads (`read_get_1sub_seq`, 8 workers)
- 4.79M GREFS/s — sequential 50/50 read+write (`mix_rw_1sub_seq`, 4 workers, 0.00% crit contention)
- 3.15M GREFS/s — multi-process Go direct CGo batch (`direct_batch_rw_seq`, 8 processes)

## http route benchmarks (`make bench-http`, 4-vCPU Xeon @ 2.20GHz, YottaDB r2.06)
- 171.0K req/s — `GET /api/health` (`BenchmarkHTTP_Health`, 5.8 µs/op, 18 allocs/op)
- 143.1K req/s — `GET /api/global/:name` (`BenchmarkHTTP_GlobalGet`, 7.0 µs/op, 21 allocs/op)
- 99.7K req/s — `GET /api/vm/status` (`BenchmarkHTTP_VMStatus`, 10.0 µs/op, 32 allocs/op)
- 89.0K req/s — `POST`+`GET /api/global/:name` (`BenchmarkHTTP_GlobalMixRW`, 53 allocs/op)
- 82.3K req/s — `POST /api/global/:name` (`BenchmarkHTTP_GlobalSet`, 12.2 µs/op, 32 allocs/op)
- 25.7K req/s — `GET /api/cats` (`BenchmarkHTTP_Cats`, MUMPS `$$C^ZDB()` JSON passthrough)
- 18.6K req/s — loopback HTTP/1.1 keep-alive `GET /api/global/:name` (`BenchmarkHTTP_TCP_GlobalGet_Parallel`)
- `; eof`
