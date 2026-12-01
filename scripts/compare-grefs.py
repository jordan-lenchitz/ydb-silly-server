#!/usr/bin/env python3
"""Compare one or more GREFS/s JSON reports against a baseline JSON report."""
import json
import sys
from collections import defaultdict


def fmt_rate(n: float) -> str:
    if n >= 1_000_000:
        return f"{n/1_000_000:,.2f}M"
    if n >= 1_000:
        return f"{n/1_000:,.1f}K"
    return f"{n:,.0f}"


def rate_of(row: dict) -> float:
    return float(row.get("grefs_per_sec", row.get("gref_per_sec", 0.0)))


def peak_by_mode(rows):
    peaks = {}
    for r in rows:
        m = r["mode"]
        if m not in peaks or rate_of(r) > rate_of(peaks[m]):
            peaks[m] = r
    return peaks


def main():
    if len(sys.argv) < 3:
        print("Usage: compare-grefs.py <baseline.json> <candidate.json> [label]", file=sys.stderr)
        sys.exit(1)

    base_path = sys.argv[1]
    cand_path = sys.argv[2]
    label = sys.argv[3] if len(sys.argv) > 3 else cand_path

    base = json.load(open(base_path))
    cand = json.load(open(cand_path))

    b_peaks = peak_by_mode(base.get("mumps", []))
    c_peaks = peak_by_mode(cand.get("mumps", []))

    print(f"GREFS/s Comparison: Baseline vs {label}")
    print()
    print("Native MUMPS Peak GREFS/s by Workload")
    print("| Workload | Baseline Peak | Optimized Peak | Speedup | Crit Contention (Base -> Opt) |")
    print("| :--- | :---: | :---: | :---: | :---: |")

    all_modes = list(b_peaks.keys()) + [m for m in c_peaks.keys() if m not in b_peaks]
    for m in all_modes:
        br = b_peaks.get(m)
        cr = c_peaks.get(m)
        if br and cr:
            br_rate = rate_of(br)
            cr_rate = rate_of(cr)
            mult = cr_rate / br_rate if br_rate > 0 else 0
            print(
                f"| {m} | {fmt_rate(br_rate)} ({br['workers']}w) "
                f"| {fmt_rate(cr_rate)} ({cr['workers']}w) "
                f"| {mult:.2f}x "
                f"| {br['crit_fail_pct']:.2f}% -> {cr['crit_fail_pct']:.2f}% |"
            )
        elif cr:
            print(
                f"| {m} | - | {fmt_rate(rate_of(cr))} ({cr['workers']}w) | new | - -> {cr['crit_fail_pct']:.2f}% |"
            )

    b_go = {g["name"].split("-")[0].replace("BenchmarkGoGREF_", "BenchmarkGoGREFS_"): g for g in base.get("go", [])}
    c_go = {g["name"].split("-")[0].replace("BenchmarkGoGREF_", "BenchmarkGoGREFS_"): g for g in cand.get("go", [])}
    if c_go:
        print()
        print("Go Native Engine GREFS/s")
        print("| Benchmark | Baseline | Optimized | Speedup | Allocs/op (Base -> Opt) |")
        print("| :--- | :---: | :---: | :---: | :---: |")
        all_go = list(b_go.keys()) + [k for k in c_go.keys() if k not in b_go]
        for k in all_go:
            bg = b_go.get(k)
            cg = c_go.get(k)
            if bg and cg:
                bg_rate = rate_of(bg)
                cg_rate = rate_of(cg)
                mult = cg_rate / bg_rate if bg_rate > 0 else 0
                print(
                    f"| {k} | {fmt_rate(bg_rate)} "
                    f"| {fmt_rate(cg_rate)} "
                    f"| {mult:.2f}x "
                    f"| {bg['allocs_per_op']} -> {cg['allocs_per_op']} |"
                )
            elif cg:
                print(f"| {k} | - | {fmt_rate(rate_of(cg))} | new | - -> {cg['allocs_per_op']} |")

    c_gomp = peak_by_mode(cand.get("go_multiproc", []))
    if c_gomp:
        print()
        print("Multi-Process Go Worker Peak GREFS/s")
        print("| Mode | Peak GREFS/s | Workers (Procs) |")
        print("| :--- | :---: | :---: |")
        for m, cr in c_gomp.items():
            print(f"| {m} | {fmt_rate(rate_of(cr))} ({rate_of(cr):,.0f}) | {cr['workers']} |")


if __name__ == "__main__":
    main()
