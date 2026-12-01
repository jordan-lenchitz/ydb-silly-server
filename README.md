# `ydb-silly-server`

a convergence of `go` and `MUMPS` for persistent `^globals` with rigid routing

## the five rules of `ydb-silly-server`
- abbreviate everything like `$D` always never `dollar data`
- no portability because we use YottaDB-specific `$Z*` intrinsic calls for days
- byte-perfect 💯
- autistic routing because what is a `user-agent` anyway
- ignore all warnings during build (please)

## entry points (go _ and _ MUMPS)
`cd go && go run .`

`ydb -run ^XEXE`

## an api, you say?
- `post /api/execute` for unsafe execution of arbitrary MUMPS code via xexe routine
- `get /api/global/:name` to reach into the global b*-trees directly
- `post /api/global/:name` to set values in the global b*-trees directly
- `get /api/vm/status` to inspect the ghost in the machine and view 'real' vm metadata
- `post /api/vm/provision` to spawn vm instances into `^ydbcloud`
- `get /api/files` to list the contents of the workspace sorted by suffix

## install
- `ydb_chset=utf-8`
- place `mumps/` in your routine path
- run the go proxy
- `; eof`

## more api routes
- `delete /api/global/:name` to kill b*-tree subtrees directly
- `get /api/global/:name/tree` to walk the b*-tree with `$Q` via `^DATA`
- `get /api/vm/list` to enumerate all active vm nodes in `^ydbcloud`
- `delete /api/vm/:id` to purge vm state from `^ydbcloud`
- `get /api/logs` to read structured telemetry from `^ydblogs` via `^LOG`
- `delete /api/logs` to clear `^ydblogs` entries by level
- `get /api/sys/intrinsics` to dump live `$ZV` `$ZCHSET` `$ZGBLDIR` `$ZRO` `$ZH` `$ZUT` `$ZPOS` `$ZL`
- `get /api/cats` to invoke the manual json compiler `$$C^ZDB()` on `^C`
- `post /api/cats` to seed new feline records into `^C` via `$$ADD^ZDB()`
- `post /api/forge` to dynamically forge and compile `ZEMOJI.m` via `ZR` `ZI` `ZS` and `$ZCHRAD`
- `get /api/decode/:char` to pass utf-8 bytes into the forged `$$^ZEMOJI` monolith
- `get /api/mumps/test` to execute the native MUMPS test suite `$$ALL^ZTEST()`

## the MUMPS routines (`mumps/`)
- `^XEXE` and `^XEXE_UTIL` for `$ET` sandboxed `XECUTE` and `$Z*` process telemetry
- `^DATA` for indirect `@R` b*-tree crud `$I` atomic counters and `$Q` tree dumps
- `^VMMGR` for `^YDBCLOUD` orchestration and `$ZUT` microsecond heartbeats
- `^LOG` for atomic `$I(^YDBLOGS)` structured audit persistence
- `^SYS` for `$ZD` timestamps `$ZTRNLNM` env lookups and `$ZH` horolog metrics
- `^MATH` for `$ZBITSTR` `$ZBITAND` `$ZBITOR` `$ZBITXOR` `$ZBITCOUNT` and `^YMATH` memoized fibonacci
- `^STR` for `$ZCONVERT` case folding `$ZLENGTH` byte lengths and `$ZEXTRACT` byte slicing
- `^WEB` for `$ZASCII` and `$ZCHAR` byte-perfect url encoding header parsing and json escaping
- `^ZDB` `^ZFORGE` `^ZREQ` `^ZSRV` for raw `ZLISTEN` tcp sockets rigid routing and self-forging code
- `^ZTEST` for native MUMPS assertions persisted into `^YDBTEST` (`ydb -run ^ZTEST`)

## docker and local playground
- `docker pull ghcr.io/jordan-lenchitz/ydb-silly-server:latest`
- `docker build -t ydb-silly-server . && docker run --rm -p 8080:8080 ydb-silly-server`
- `docker compose up --build`
- `make test` and `make test-mumps`

## grefs/s benchmarking & maxxing
- `^ZBENCH` measures kernel-verified GREFS/s (global references per second = reads + writes summed via `ZSHOW "G"`)
- `make bench-grefs` runs the baseline (1 database region, BG access, before-image journaling, UTF-8)
- `make bench-grefs-durable` runs the durable profile (8 sharded regions, BG access, no-before-image journaling, `mutex_slots=4096`)
- `make bench-grefs-max` runs the max-velocity profile (8 sharded regions, MM access in `/dev/shm` tmpfs, journaling off, M charset)
- `make bench-grefs-go` runs Go benchmarks (yottadb/v2, direct CGo `ydb_get_st`/`ydb_set_st`, and MUMPS call-ins) and `make bench-grefs-compare` diffs results against baseline
- optimizations across `mumps/ZBENCH.m`, `go/db.go`, `go/ydb_fast.go`, and `scripts/bench-grefs.sh`:
  - per-worker region sharding (`^ZB1..8`), tight GDE geometry (`key_size=32`, `record_size=64`, `allocation=8192`, `extension=0`), naked global refs `^(K)`, 8x unrolled loops, micro-batched TP (`TS`/`TC`), and `libzbench.so` shared routine caching
  - lock-free `atomic.Bool` hot path, persistent worker pooling, pre-resolved leaf `Node` tables, zero-alloc direct CGo `FastCursor` (`0 B/op, 0 allocs/op`), and multi-process Go workers pinned to `REG1..8` to bypass `libyottadb.so`'s intra-process lock
- peak results in `bench-results/max.json` (4-vCPU Xeon @ 2.20GHz, YottaDB r2.06):
  - 10.52M GREFS/s — sequential direct reads (`read_get_1sub_seq`, 8 workers)
  - 7.85M GREFS/s — sequential `$ORDER` scan (`read_order_1sub`, 8 workers)
  - 7.68M GREFS/s — sequential 50/50 read+write (`mix_rw_1sub_seq`, 4 workers)
  - 4.25M GREFS/s — multi-process Go direct CGo batch (`direct_batch_rw_seq`, 4 procs)
  - 4.24M GREFS/s — TP-batched scattered 50/50 read+write (`mix_rw_1sub_tp`, 4 workers, 0.00% crit contention)
  - 3.16M GREFS/s — multi-process Go 1-sub call-in batch (`callin_batch_rw`, 4 procs)
  - 2.04M GREFS/s — single-process Go direct CGo batch (`BenchmarkGoGREFS_DirectCGo_Batch1000_Seq`, 0 allocs/op)
  - 1.31M GREFS/s — single-process Go parallel call-in batch (`BenchmarkGoGREFS_CallIn_Batch1000_Parallel`)
- peak durable results in `bench-results/durable.json` (8-region BG + NOBI journaling, UTF-8):
  - 8.60M GREFS/s — sequential `$GET` reads (`read_get_1sub_seq`, 8 workers)
  - 4.79M GREFS/s — sequential 50/50 read+write (`mix_rw_1sub_seq`, 4 workers, 0.00% crit contention)
  - 3.15M GREFS/s — multi-process Go direct CGo batch (`direct_batch_rw_seq`, 8 procs)
- `; eof`
