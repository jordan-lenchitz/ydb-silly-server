#!/usr/bin/env bash
# Reproducible local MUMPS & Go GREFS/s (Global References/sec) benchmark apparatus
# Verifies every single global reference via YottaDB's internal ZSHOW "G" counters.
#
# Usage:
#   ./scripts/bench-grefs.sh --fresh --profile baseline --out bench-results/baseline.json
#   ./scripts/bench-grefs.sh --fresh --profile durable  --out bench-results/durable.json
#   ./scripts/bench-grefs.sh --fresh --profile max      --out bench-results/max.json
#   ./scripts/bench-grefs.sh --fresh --regions 8 --access MM --block-size 32768 --journal off --statshare 0 --chset M --tmpfs

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"

PROFILE="baseline"
DUR=3
KEYS=10000
VLEN=32
WORKERS_CSV="1,2,4,8"
MODES_CSV="mix_rw,mix_80r20w,read_get,read_order,write_set,write_incr"
BENCH_DIR=""
OUT_JSON=""
SKIP_GO=0
SKIP_GO_MP=0
GO_MP_MODES_CSV="direct_mix_rw,direct_batch_rw,direct_batch_rw_seq,callin_batch_rw"
FRESH=0
GO_BENCHTIME="2s"

# Tunable DB/runtime knobs (empty = inherit from profile)
REGIONS=""
ACCESS=""
BLOCK_SIZE=""
BUFFERS=""
JOURNAL=""
ASYNCIO=""
STATSHARE=""
CHSET=""
USE_TMPFS=""
PIN_CPU=0

# First pass: detect --profile so explicit flags always override preset values
ARGS=("$@")
for ((i=0; i<${#ARGS[@]}; i++)); do
    if [ "${ARGS[$i]}" = "--profile" ] && [ $((i+1)) -lt ${#ARGS[@]} ]; then
        PROFILE="${ARGS[$((i+1))]}"
    fi
done

case "$PROFILE" in
    baseline)
        REGIONS=0
        ACCESS="BG"
        BLOCK_SIZE=4096
        BUFFERS=10000
        JOURNAL="bi"
        ASYNCIO=0
        STATSHARE=1
        CHSET="UTF-8"
        USE_TMPFS=0
        ;;
    durable)
        REGIONS=8
        ACCESS="BG"
        BLOCK_SIZE=4096
        BUFFERS=4096
        JOURNAL="nobi"
        ASYNCIO=0
        STATSHARE=0
        CHSET="UTF-8"
        USE_TMPFS=0
        ;;
    max)
        REGIONS=8
        ACCESS="MM"
        BLOCK_SIZE=4096
        BUFFERS=4096
        JOURNAL="off"
        ASYNCIO=0
        STATSHARE=0
        CHSET="M"
        USE_TMPFS=1
        ;;
    *)
        echo "Unknown profile: $PROFILE (expected baseline|durable|max)" >&2
        exit 1
        ;;
esac

while [ $# -gt 0 ]; do
    case "$1" in
        --profile) shift ;;
        --dur) DUR="$2"; shift ;;
        --keys) KEYS="$2"; shift ;;
        --vlen) VLEN="$2"; shift ;;
        --workers) WORKERS_CSV="$2"; shift ;;
        --modes) MODES_CSV="$2"; shift ;;
        --dir) BENCH_DIR="$2"; shift ;;
        --out) OUT_JSON="$2"; shift ;;
        --chset) CHSET="$2"; shift ;;
        --go-benchtime) GO_BENCHTIME="$2"; shift ;;
        --regions) REGIONS="$2"; shift ;;
        --access) ACCESS="$2"; shift ;;
        --block-size) BLOCK_SIZE="$2"; shift ;;
        --buffers) BUFFERS="$2"; shift ;;
        --journal) JOURNAL="$2"; shift ;;
        --asyncio) ASYNCIO="$2"; shift ;;
        --statshare) STATSHARE="$2"; shift ;;
        --tmpfs) USE_TMPFS=1 ;;
        --no-tmpfs) USE_TMPFS=0 ;;
        --pin) PIN_CPU=1 ;;
        --skip-go) SKIP_GO=1 ;;
        --skip-go-mp) SKIP_GO_MP=1 ;;
        --go-mp-modes) GO_MP_MODES_CSV="$2"; shift ;;
        --fresh) FRESH=1 ;;
        -h|--help)
            sed -n '2,10p' "$0" | sed 's/^# \{0,1\}//'
            exit 0
            ;;
        *) echo "Unknown argument: $1" >&2; exit 1 ;;
    esac
    shift
done

if [ -z "$BENCH_DIR" ]; then
    if [ "$USE_TMPFS" -eq 1 ] && [ -d /dev/shm ] && [ -w /dev/shm ]; then
        BENCH_DIR="/dev/shm/ydb-bench-data"
    else
        BENCH_DIR="${YDB_BENCH_DIR:-${REPO_ROOT}/ydb-bench-data}"
    fi
fi

YDB_DIST_DIR="${ydb_dist:-}"
if [ -z "$YDB_DIST_DIR" ] || [ ! -f "$YDB_DIST_DIR/ydb_env_set" ]; then
    for search_root in /usr/local/lib/yottadb /opt/yottadb; do
        if [ -d "$search_root" ]; then
            cand="$(find "$search_root" -maxdepth 2 -name ydb_env_set -exec dirname {} \; 2>/dev/null | head -n 1 || true)"
            if [ -n "$cand" ] && [ -f "$cand/ydb_env_set" ]; then
                YDB_DIST_DIR="$cand"
                break
            fi
        fi
    done
fi
if [ -z "$YDB_DIST_DIR" ] || [ ! -f "$YDB_DIST_DIR/ydb_env_set" ]; then
    echo "[ERROR] Could not locate ydb_env_set. Install YottaDB first (make install-ydb)." >&2
    exit 1
fi

if [ "$FRESH" -eq 1 ]; then
    rm -rf "$BENCH_DIR"
fi
mkdir -p "$BENCH_DIR"

export ydb_chset="$CHSET"
export ydb_dir="$BENCH_DIR"
export ydb_statshare="$STATSHARE"
# shellcheck disable=SC1091
set +u
. "$YDB_DIST_DIR/ydb_env_set"
set -u
OBJ_DIR="${BENCH_DIR}/obj_${CHSET}"
mkdir -p "$OBJ_DIR"
export ydb_routines="${OBJ_DIR}(${REPO_ROOT}/mumps) ${ydb_routines}"
export PKG_CONFIG_PATH="${YDB_DIST_DIR}:/usr/local/lib/pkgconfig:/usr/share/pkgconfig"

# Ensure clean DB state
"$ydb_dist/mupip" rundown -region "*" >/dev/null 2>&1 || true

# Configure GDE multi-region sharding & DB engine parameters when customized
TMP_RUN_DIR="$(mktemp -d /tmp/ydb_grefs_bench.XXXXXX)"
trap 'rm -rf "$TMP_RUN_DIR"' EXIT

MAX_W="$(python3 -c "print(max(int(x) for x in '${WORKERS_CSV}'.split(',') if x.strip()))")"

configure_db() {
    local dat_dir="${BENCH_DIR}/regions"
    mkdir -p "$dat_dir"

    local gde_script="${TMP_RUN_DIR}/setup.gde"
    : > "$gde_script"

    if [ "$REGIONS" -gt 0 ]; then
        local nreg="$REGIONS"
        local rec_size=$((VLEN + 32))
        if [ "$rec_size" -lt 64 ]; then
            rec_size=64
        fi
        for r in $(seq 1 "$nreg"); do
            local rnext=$((r + 1))
            local rgo=$((100 + r))
            local rgonext=$((100 + r + 1))
            local rci=$((90 + r - 1))
            local rcinext=$((90 + r))
            local seg_opts="-access_method=${ACCESS} -block_size=${BLOCK_SIZE} -allocation=8192 -extension=0"
            if [ "$ACCESS" = "BG" ]; then
                seg_opts="${seg_opts} -global_buffer_count=${BUFFERS}"
                if [ "$ASYNCIO" -eq 1 ]; then
                    seg_opts="${seg_opts} -asyncio"
                fi
            fi
            cat >> "$gde_script" <<EOF
add -segment SEG${r} -file="${dat_dir}/reg${r}.dat" ${seg_opts}
add -region REG${r} -dynamic=SEG${r} -key_size=32 -record_size=${rec_size} -stats
add -name ZBENCH(${r}:${rnext}) -region=REG${r}
add -name ZBENCH(${rci}:${rcinext}) -region=REG${r}
add -name ZB${r} -region=REG${r}
add -name ZBENCHGO(${r}:${rnext}) -region=REG${r}
add -name ZBENCHGO(${rgo}:${rgonext}) -region=REG${r}
EOF
        done
        echo "exit" >> "$gde_script"

        "$ydb_dist/yottadb" -run GDE < "$gde_script" >/dev/null
        for r in $(seq 1 "$nreg"); do
            if [ ! -f "${dat_dir}/reg${r}.dat" ]; then
                "$ydb_dist/mupip" create -region="REG${r}" >/dev/null
            fi
            apply_region_tuning "REG${r}" "${dat_dir}/reg${r}.mjl"
        done
    else
        # Single DEFAULT region tuning (only touch if not default baseline)
        if [ "$PROFILE" != "baseline" ] || [ "$ACCESS" != "BG" ] || [ "$BLOCK_SIZE" != "4096" ] || [ "$JOURNAL" != "bi" ] || [ "$STATSHARE" -ne 1 ] || [ "$ASYNCIO" -ne 0 ]; then
            local seg_opts="-access_method=${ACCESS} -block_size=${BLOCK_SIZE}"
            if [ "$ACCESS" = "BG" ]; then
                seg_opts="${seg_opts} -global_buffer_count=${BUFFERS}"
                if [ "$ASYNCIO" -eq 1 ]; then
                    seg_opts="${seg_opts} -asyncio"
                fi
            fi
            cat >> "$gde_script" <<EOF
change -segment DEFAULT ${seg_opts}
change -region DEFAULT -stats
exit
EOF
            # Recreate DEFAULT .dat if changing block size/access method on fresh DB
            rm -f "${BENCH_DIR}"/*/g/yottadb.dat "${BENCH_DIR}"/*/g/yottadb.mjl 2>/dev/null || true
            "$ydb_dist/yottadb" -run GDE < "$gde_script" >/dev/null
            "$ydb_dist/mupip" create -region=DEFAULT >/dev/null 2>&1 || true
            apply_region_tuning "DEFAULT" "${BENCH_DIR}/yottadb_default.mjl"
        fi
    fi
}

apply_region_tuning() {
    local reg="$1"
    local jnl_file="$2"
    if [ "$ACCESS" = "BG" ]; then
        "$ydb_dist/mupip" set -mutex_slots=4096 -reserved_bytes=0 -region="$reg" >/dev/null 2>&1 || true
    fi
    case "$JOURNAL" in
        off)
            "$ydb_dist/mupip" set -journal=disable -region="$reg" >/dev/null 2>&1 || true
            ;;
        nobi)
            "$ydb_dist/mupip" set -journal="enable,on,nobefore_image,buffer_size=4096,nosync_io,filename=${jnl_file}" -region="$reg" >/dev/null
            ;;
        bi)
            "$ydb_dist/mupip" set -journal="enable,on,before_image,buffer_size=2312,nosync_io,filename=${jnl_file}" -region="$reg" >/dev/null
            ;;
        *)
            echo "Unknown journal mode: $JOURNAL (expected off|nobi|bi)" >&2
            exit 1
            ;;
    esac
}

if [ "$FRESH" -eq 1 ]; then
    configure_db
fi

# Pre-compile ZBENCH.m into a shared library .so so worker processes mmap it directly
"$ydb_dist/mumps" -object="${OBJ_DIR}/ZBENCH.o" "${REPO_ROOT}/mumps/ZBENCH.m" >/dev/null 2>&1 || "$ydb_dist/yottadb" -run %XCMD 'ZL "ZBENCH.m"' >/dev/null
if [ -f "${OBJ_DIR}/ZBENCH.o" ] && command -v gcc >/dev/null 2>&1; then
    if gcc -shared -o "${OBJ_DIR}/libzbench.so" "${OBJ_DIR}/ZBENCH.o" 2>/dev/null; then
        export ydb_routines="${OBJ_DIR}/libzbench.so ${ydb_routines}"
    fi
fi

YDB_REL="$("$ydb_dist/yottadb" -run %XCMD 'W $ZYRELEASE')"
YDB_CHSET_LIVE="$("$ydb_dist/yottadb" -run %XCMD 'W $ZCHSET')"
NCPU="$(nproc 2>/dev/null || echo 4)"

echo "================================================================================"
echo " ⚡ YOTTADB GREFS/S BENCHMARK APPARATUS [profile=${PROFILE}]"
echo "================================================================================"
echo " YottaDB:  ${YDB_REL} (chset=${YDB_CHSET_LIVE})"
echo " DB Dir:   ${BENCH_DIR} (tmpfs=${USE_TMPFS})"
echo " Engine:   regions=${REGIONS:-default(1)} | access=${ACCESS} | block=${BLOCK_SIZE}B | jnl=${JOURNAL} | aio=${ASYNCIO} | statshare=${STATSHARE} | pin=${PIN_CPU}"
echo " Config:   dur=${DUR}s | keys=${KEYS}/worker | vlen=${VLEN}B | workers=${WORKERS_CSV}"
echo " Modes:    ${MODES_CSV}"
echo "--------------------------------------------------------------------------------"

# Seed partitions 1..MAX_W in parallel (both ^ZBENCH(w,*) and ^ZB<w>(*))
echo "[1/3] Seeding ${MAX_W} worker partitions (${KEYS} keys each)..."
SEED_PIDS=()
for w in $(seq 1 "$MAX_W"); do
    ZBENCH_ACT=seed ZBENCH_WID="$w" ZBENCH_KEYS="$KEYS" ZBENCH_VLEN="$VLEN" \
        "$ydb_dist/yottadb" -run CLI^ZBENCH >"${TMP_RUN_DIR}/seed_${w}.out" &
    SEED_PIDS+=($!)
done
for pid in "${SEED_PIDS[@]}"; do
    wait "$pid"
done
echo "      Seeded cleanly."

# Capture DB fileheader of REG1 (if sharded) or DEFAULT (dse writes to stderr)
if [ "$REGIONS" -gt 0 ]; then
    FHEAD="$("$ydb_dist/dse" <<'EOF' 2>&1 || true
find -region=REG1
dump -fileheader
exit
EOF
)"
else
    FHEAD="$("$ydb_dist/dse" dump -fileheader 2>&1 || true)"
fi

echo "[2/3] Running Native MUMPS GREFS/s benchmarks (ZSHOW \"G\" verified)..."
RAW_MUMPS_FILE="${TMP_RUN_DIR}/mumps_results.tsv"
: > "$RAW_MUMPS_FILE"

IFS=',' read -ra MODES_ARR <<< "$MODES_CSV"
IFS=',' read -ra WORKERS_ARR <<< "$WORKERS_CSV"

for mode in "${MODES_ARR[@]}"; do
    mode="$(echo "$mode" | xargs)"
    [ -z "$mode" ] && continue
    for wcount in "${WORKERS_ARR[@]}"; do
        wcount="$(echo "$wcount" | xargs)"
        [ -z "$wcount" ] && continue

        START_UT="$(python3 -c 'import time; print(int(time.time()*1_000_000) + 350_000)')"

        PIDS=()
        for wid in $(seq 1 "$wcount"); do
            if [ "$PIN_CPU" -eq 1 ] && command -v taskset >/dev/null 2>&1; then
                core=$(((wid - 1) % NCPU))
                ZBENCH_ACT=run \
                ZBENCH_MODE="$mode" \
                ZBENCH_WID="$wid" \
                ZBENCH_KEYS="$KEYS" \
                ZBENCH_DUR="$DUR" \
                ZBENCH_VLEN="$VLEN" \
                ZBENCH_STARTUT="$START_UT" \
                    taskset -c "$core" "$ydb_dist/yottadb" -run CLI^ZBENCH >"${TMP_RUN_DIR}/w_${mode}_${wcount}_${wid}.out" &
            else
                ZBENCH_ACT=run \
                ZBENCH_MODE="$mode" \
                ZBENCH_WID="$wid" \
                ZBENCH_KEYS="$KEYS" \
                ZBENCH_DUR="$DUR" \
                ZBENCH_VLEN="$VLEN" \
                ZBENCH_STARTUT="$START_UT" \
                    "$ydb_dist/yottadb" -run CLI^ZBENCH >"${TMP_RUN_DIR}/w_${mode}_${wcount}_${wid}.out" &
            fi
            PIDS+=($!)
        done

        for pid in "${PIDS[@]}"; do
            wait "$pid"
        done

        for wid in $(seq 1 "$wcount"); do
            line="$(cat "${TMP_RUN_DIR}/w_${mode}_${wcount}_${wid}.out" | tr -d '\r\n')"
            printf '%s\t%s\t%s\n' "$mode" "$wcount" "$line" >> "$RAW_MUMPS_FILE"
        done
    done
    # Keep journal disk usage bounded across multi-mode durable runs
    if [ "$JOURNAL" != "off" ] && [ "$REGIONS" -gt 0 ]; then
        for r in $(seq 1 "$REGIONS"); do
            "$ydb_dist/mupip" set -journal="on" -region="REG${r}" >/dev/null 2>&1 || true
        done
        rm -f "${BENCH_DIR}/regions/"*.mjl_* 2>/dev/null || true
    fi
done

GO_BENCH_OUT="${TMP_RUN_DIR}/go_bench.txt"
: > "$GO_BENCH_OUT"
RAW_GO_MP_FILE="${TMP_RUN_DIR}/go_mp_results.tsv"
: > "$RAW_GO_MP_FILE"
if [ "$SKIP_GO" -eq 0 ]; then
    echo "[3/4] Running Go Native Engine GREFS/s benchmarks (benchtime=${GO_BENCHTIME})..."
    (
        cd "${REPO_ROOT}/go"
        go test -run='^$' -bench='^BenchmarkGoGREFS_' -benchtime="${GO_BENCHTIME}" -benchmem ./... \
            | tee "$GO_BENCH_OUT" >/dev/null
    )
    if [ "$SKIP_GO_MP" -eq 0 ] && [ -n "$GO_MP_MODES_CSV" ]; then
        echo "[4/4] Running Multi-Process Go Worker GREFS/s benchmarks (${GO_MP_MODES_CSV})..."
        GO_MP_BIN="${TMP_RUN_DIR}/go_grefs.test"
        (
            cd "${REPO_ROOT}/go"
            go test -c -o "$GO_MP_BIN" .
        )
        IFS=',' read -ra GO_MP_MODES_ARR <<< "$GO_MP_MODES_CSV"
        for gmode in "${GO_MP_MODES_ARR[@]}"; do
            gmode="$(echo "$gmode" | xargs)"
            [ -z "$gmode" ] && continue
            for wcount in "${WORKERS_ARR[@]}"; do
                wcount="$(echo "$wcount" | xargs)"
                [ -z "$wcount" ] && continue

                START_UT="$(python3 -c 'import time; print(int(time.time()*1_000_000) + 350_000)')"
                PIDS=()
                for wid in $(seq 1 "$wcount"); do
                    if [ "$PIN_CPU" -eq 1 ] && command -v taskset >/dev/null 2>&1; then
                        core=$(((wid - 1) % NCPU))
                        YDB_GO_WORKER=1 \
                        YDB_GO_MODE="$gmode" \
                        YDB_GO_WID="$wid" \
                        YDB_GO_KEYS="$KEYS" \
                        YDB_GO_DUR="$DUR" \
                        YDB_GO_STARTUT="$START_UT" \
                            taskset -c "$core" "$GO_MP_BIN" -test.run='^TestGoGREFSMultiProcWorker$' >"${TMP_RUN_DIR}/gomp_${gmode}_${wcount}_${wid}.out" 2>&1 &
                    else
                        YDB_GO_WORKER=1 \
                        YDB_GO_MODE="$gmode" \
                        YDB_GO_WID="$wid" \
                        YDB_GO_KEYS="$KEYS" \
                        YDB_GO_DUR="$DUR" \
                        YDB_GO_STARTUT="$START_UT" \
                            "$GO_MP_BIN" -test.run='^TestGoGREFSMultiProcWorker$' >"${TMP_RUN_DIR}/gomp_${gmode}_${wcount}_${wid}.out" 2>&1 &
                    fi
                    PIDS+=($!)
                done
                for pid in "${PIDS[@]}"; do
                    wait "$pid" || true
                done
                for wid in $(seq 1 "$wcount"); do
                    line="$(grep '^GO_WORKER|' "${TMP_RUN_DIR}/gomp_${gmode}_${wcount}_${wid}.out" | head -n 1 | tr -d '\r\n' || true)"
                    if [ -n "$line" ]; then
                        printf '%s\t%s\t%s\n' "$gmode" "$wcount" "$line" >> "$RAW_GO_MP_FILE"
                    fi
                done
            done
        done
    fi
else
    echo "[3/4] Skipping Go benchmarks (--skip-go)."
fi

FHEAD_FILE="${TMP_RUN_DIR}/fhead.txt"
printf '%s\n' "$FHEAD" > "$FHEAD_FILE"

python3 - "$RAW_MUMPS_FILE" "$GO_BENCH_OUT" "$RAW_GO_MP_FILE" "$FHEAD_FILE" "$OUT_JSON" "$YDB_REL" "$YDB_CHSET_LIVE" "$DUR" "$KEYS" "$VLEN" "$BENCH_DIR" "$PROFILE" "$REGIONS" "$USE_TMPFS" "$PIN_CPU" <<'PYEOF'
import json
import os
import platform
import re
import sys
from collections import defaultdict
from datetime import datetime, timezone

(
    raw_mumps_path, go_bench_path, raw_go_mp_path, fhead_path, out_json,
    ydb_rel, ydb_chset, dur, keys, vlen, bench_dir,
    profile, regions, use_tmpfs, pin_cpu
) = sys.argv[1:]

def parse_cpu():
    try:
        with open("/proc/cpuinfo") as f:
            for line in f:
                if line.startswith("model name"):
                    return line.split(":", 1)[1].strip()
    except OSError:
        pass
    return platform.processor() or "unknown"

def parse_fhead(path):
    text = open(path).read() if os.path.exists(path) else ""
    patterns = {
        "access_method": r"Access method\s+(\S+)",
        "global_buffers": r"Global Buffers\s+(\d+)",
        "block_size": r"Block size \(in bytes\)\s+(\d+)",
        "journal_state": r"Journal State\s+(.+?)(?:\s{2,}|\n|$)",
        "journal_before_image": r"Journal Before imaging\s+(\S+)",
        "journal_sync_io": r"Journal Sync IO\s+(\S+)",
        "async_io": r"Async IO\s+(\S+)",
        "shares_gvstats": r"DB shares gvstats\s+(\S+)",
        "mutex_type": r"Mutex Manager Type\s+(.+)",
    }
    meta = {}
    for k, pat in patterns.items():
        m = re.search(pat, text)
        meta[k] = m.group(1).strip() if m else "N/A"
    return meta

fhead_meta = parse_fhead(fhead_path)

groups = defaultdict(list)
order = []
with open(raw_mumps_path) as f:
    for line in f:
        line = line.strip()
        if not line:
            continue
        parts = line.split("\t", 2)
        if len(parts) != 3:
            continue
        mode, wcount_s, kv_s = parts
        wcount = int(wcount_s)
        key = (mode, wcount)
        if key not in groups:
            order.append(key)
        kv = {}
        for item in kv_s.split("|"):
            if "=" in item:
                k, v = item.split("=", 1)
                kv[k] = v
        groups[key].append(kv)

mumps_rows = []
for mode, wcount in order:
    rows = groups[(mode, wcount)]
    t0_min = min(int(r["t0"]) for r in rows)
    t1_max = max(int(r["t1"]) for r in rows)
    wall_s = max((t1_max - t0_min) / 1_000_000.0, 1e-6)
    grefs = sum(int(r["grefs"]) for r in rows)
    reads = sum(int(r["reads"]) for r in rows)
    writes = sum(int(r["writes"]) for r in rows)
    ops = sum(int(r["ops"]) for r in rows)
    drd = sum(int(r["drd"]) for r in rows)
    dwt = sum(int(r["dwt"]) for r in rows)
    jrl = sum(int(r["jrl"]) for r in rows)
    jfw = sum(int(r["jfw"]) for r in rows)
    cat = sum(int(r["cat"]) for r in rows)
    cft = sum(int(r["cft"]) for r in rows)
    cqt = sum(int(r["cqt"]) for r in rows)
    cyt = sum(int(r["cyt"]) for r in rows)
    dfl = sum(int(r["dfl"]) for r in rows)
    dfs = sum(int(r["dfs"]) for r in rows)

    grefs_s = grefs / wall_s
    read_s = reads / wall_s
    write_s = writes / wall_s
    cft_pct = (100.0 * cft / cat) if cat > 0 else 0.0

    mumps_rows.append({
        "mode": mode,
        "workers": wcount,
        "wall_sec": round(wall_s, 4),
        "grefs": grefs,
        "reads": reads,
        "writes": writes,
        "ops_loop": ops,
        "grefs_per_sec": round(grefs_s, 1),
        "reads_per_sec": round(read_s, 1),
        "writes_per_sec": round(write_s, 1),
        "drd": drd,
        "dwt": dwt,
        "jrl": jrl,
        "jfw": jfw,
        "cat": cat,
        "cft": cft,
        "cqt": cqt,
        "cyt": cyt,
        "crit_fail_pct": round(cft_pct, 2),
        "dfl": dfl,
        "dfs": dfs,
    })

go_rows = []
if os.path.exists(go_bench_path):
    for line in open(go_bench_path):
        line = line.strip()
        if not line.startswith("BenchmarkGoGREFS_"):
            continue
        name = line.split()[0]
        m_grefs = re.search(r"([\d.]+)\s+GREFS/s", line)
        m_ns = re.search(r"([\d.]+)\s+ns/op", line)
        m_b = re.search(r"(\d+)\s+B/op", line)
        m_alloc = re.search(r"(\d+)\s+allocs/op", line)
        go_rows.append({
            "name": name,
            "grefs_per_sec": round(float(m_grefs.group(1)), 1) if m_grefs else 0.0,
            "ns_per_op": round(float(m_ns.group(1)), 1) if m_ns else 0.0,
            "bytes_per_op": int(m_b.group(1)) if m_b else 0,
            "allocs_per_op": int(m_alloc.group(1)) if m_alloc else 0,
        })

go_mp_rows = []
if os.path.exists(raw_go_mp_path):
    mp_groups = defaultdict(list)
    mp_order = []
    with open(raw_go_mp_path) as f:
        for line in f:
            line = line.strip()
            if not line:
                continue
            parts = line.split("\t", 2)
            if len(parts) != 3:
                continue
            gmode, wcount_s, kv_s = parts
            wcount = int(wcount_s)
            key = (gmode, wcount)
            if key not in mp_groups:
                mp_order.append(key)
            kv = {}
            for item in kv_s.split("|"):
                if "=" in item:
                    k, v = item.split("=", 1)
                    kv[k] = v
            mp_groups[key].append(kv)
    for gmode, wcount in mp_order:
        rows = mp_groups[(gmode, wcount)]
        t0_min = min(int(r["t0"]) for r in rows)
        t1_max = max(int(r["t1"]) for r in rows)
        wall_s = max((t1_max - t0_min) / 1_000_000.0, 1e-6)
        grefs = sum(int(r["grefs"]) for r in rows)
        go_mp_rows.append({
            "mode": gmode,
            "workers": wcount,
            "wall_sec": round(wall_s, 4),
            "grefs": grefs,
            "grefs_per_sec": round(grefs / wall_s, 1),
        })

def fmt_rate(n):
    if n >= 1_000_000:
        return f"{n/1_000_000:,.2f}M"
    if n >= 1_000:
        return f"{n/1_000:,.1f}K"
    return f"{n:,.0f}"

print()
print("Environment & DB Configuration")
print(f"- Profile: {profile} | regions={regions} | tmpfs={use_tmpfs} | pin={pin_cpu}")
print(f"- Host: {platform.machine()} | {os.cpu_count()} vCPUs | {parse_cpu()}")
print(f"- YottaDB: {ydb_rel} | chset={ydb_chset} | access={fhead_meta['access_method']} | block={fhead_meta['block_size']}B | buffers={fhead_meta['global_buffers']}")
print(f"- Journaling: state={fhead_meta['journal_state']} | before_image={fhead_meta['journal_before_image']} | async_io={fhead_meta['async_io']} | statshare={fhead_meta['shares_gvstats']}")
print()

print("Native MUMPS GREFS/s (Kernel-Verified via ZSHOW \"G\")")
print("| Workload | Workers | Total GREFS/s | Reads/s | Writes/s | Crit Contention (CFT/CAT) | Jnl Writes (JFW) | Disk W (DWT) | Flushes (DFL) |")
print("| :--- | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: |")
for r in mumps_rows:
    print(
        f"| {r['mode']} | {r['workers']} | {fmt_rate(r['grefs_per_sec'])} ({r['grefs_per_sec']:,.0f}) "
        f"| {fmt_rate(r['reads_per_sec'])} | {fmt_rate(r['writes_per_sec'])} "
        f"| {r['crit_fail_pct']:.2f}% ({r['cft']:,}/{r['cat']:,}) "
        f"| {r['jfw']:,} | {r['dwt']:,} | {r['dfl']:,} |"
    )

if go_rows:
    print()
    print("Go Native Engine GREFS/s (lang.yottadb.com/go/yottadb/v2)")
    print("| Benchmark | Total GREFS/s | ns/op | B/op | allocs/op |")
    print("| :--- | :---: | :---: | :---: | :---: |")
    for g in go_rows:
        print(
            f"| {g['name']} | {fmt_rate(g['grefs_per_sec'])} ({g['grefs_per_sec']:,.0f}) "
            f"| {g['ns_per_op']:,.1f} | {g['bytes_per_op']:,} | {g['allocs_per_op']:,} |"
        )

if go_mp_rows:
    print()
    print("Multi-Process Go Worker GREFS/s (Zero Intra-Process Lock Contention)")
    print("| Mode | Workers (Procs) | Total GREFS/s | Total GREFs | Wall (s) |")
    print("| :--- | :---: | :---: | :---: | :---: |")
    for r in go_mp_rows:
        print(
            f"| {r['mode']} | {r['workers']} | {fmt_rate(r['grefs_per_sec'])} ({r['grefs_per_sec']:,.0f}) "
            f"| {r['grefs']:,} | {r['wall_sec']:.3f} |"
        )

best_mix = max((r for r in mumps_rows if r["mode"].startswith("mix_rw")), key=lambda x: x["grefs_per_sec"], default=None)
best_any = max(mumps_rows, key=lambda x: x["grefs_per_sec"], default=None)
best_gomp = max(go_mp_rows, key=lambda x: x["grefs_per_sec"], default=None)
print()
print("Headline Peak Numbers")
if best_mix:
    print(f"- Peak 50/50 R+W Summed ({best_mix['mode']}): {fmt_rate(best_mix['grefs_per_sec'])} GREFS/s ({best_mix['grefs_per_sec']:,.0f}/s @ {best_mix['workers']} workers)")
if best_any:
    print(f"- Peak Overall ({best_any['mode']}): {fmt_rate(best_any['grefs_per_sec'])} GREFS/s ({best_any['grefs_per_sec']:,.0f}/s @ {best_any['workers']} workers)")
if best_gomp:
    print(f"- Peak Multi-Process Go ({best_gomp['mode']}): {fmt_rate(best_gomp['grefs_per_sec'])} GREFS/s ({best_gomp['grefs_per_sec']:,.0f}/s @ {best_gomp['workers']} procs)")

report = {
    "timestamp_utc": datetime.now(timezone.utc).isoformat(),
    "profile": profile,
    "host": {
        "arch": platform.machine(),
        "vcpus": os.cpu_count(),
        "cpu": parse_cpu(),
    },
    "yottadb": {
        "release": ydb_rel,
        "chset": ydb_chset,
        "bench_dir": bench_dir,
        "regions": int(regions),
        "tmpfs": bool(int(use_tmpfs)),
        "pin_cpu": bool(int(pin_cpu)),
        "fileheader": fhead_meta,
    },
    "params": {
        "dur_sec": int(dur),
        "keys_per_worker": int(keys),
        "vlen_bytes": int(vlen),
    },
    "mumps": mumps_rows,
    "go": go_rows,
    "go_multiproc": go_mp_rows,
}

if out_json:
    os.makedirs(os.path.dirname(os.path.abspath(out_json)), exist_ok=True)
    with open(out_json, "w") as f:
        json.dump(report, f, indent=2)
    print(f"\nSaved JSON report to: {out_json}")
PYEOF
