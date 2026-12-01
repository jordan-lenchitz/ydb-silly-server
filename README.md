# `ydb-silly-server`

a convergence of `go` and `MUMPS` for persistent `^globals` with rigid routing

## the five rules of `ydb-silly-server`
- abbreviate everything like `$D` always never `dollar data`
- no portability because we use YottaDB-specific `$Z*` intrinsic calls for days
- byte-perfect 💯
- autistic routing because what is a `user-agent` anyway
- ignore all warnings during build (please)

## install
- `ydb_chset=utf-8`
- place `mumps/` in your routine path
- run the go proxy

## entry points (go _ and _ MUMPS)
`cd go && go run .`

`ydb -run ^XEXE`

## docker and local playground
- `docker pull ghcr.io/jordan-lenchitz/ydb-silly-server:latest`
- `docker build -t ydb-silly-server . && docker run --rm -p 8080:8080 ydb-silly-server`
- `docker compose up --build`
- `make test` and `make test-mumps`

## docs
- [api routes](docs/api.md)
- [MUMPS routines](docs/mumps.md)
- [grefs/s benchmarking & maxxing](docs/benchmarks.md)
- `; eof`
