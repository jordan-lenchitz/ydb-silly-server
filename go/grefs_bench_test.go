package main

import (
	"fmt"
	"os"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"lang.yottadb.com/go/yottadb/v2"
)

const (
	benchKeySpace = 10000
	benchStride   = 7919
	benchPayload  = "YDB-GO-GREFS-BENCHMARK-123456789"
)

func seedGoBenchKeys(b *testing.B, wid int) {
	b.Helper()
	s := OpenSession()
	if s == nil {
		return
	}
	defer s.Close()
	part := s.Child("ZBENCHGO", wid)
	for i := 1; i <= benchKeySpace; i++ {
		s.SetStr(s.IndexInt(part, i), benchPayload)
	}
}

func cleanupGoBench(wid int) {
	KillGlobal("ZBENCHGO", wid)
}

func BenchmarkGoGREFS_Get(b *testing.B) {
	if !IsDBConnected() {
		b.Skip("YottaDB not connected")
	}
	seedGoBenchKeys(b, 1)
	defer cleanupGoBench(1)

	k := 1
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = GetGlobal("ZBENCHGO", 1, IntSub(k))
		k += benchStride
		if k > benchKeySpace {
			k -= benchKeySpace
		}
	}
	b.StopTimer()
	secs := b.Elapsed().Seconds()
	if secs > 0 {
		b.ReportMetric(float64(b.N)/secs, "GREFS/s")
	}
}

func BenchmarkGoGREFS_Set(b *testing.B) {
	if !IsDBConnected() {
		b.Skip("YottaDB not connected")
	}
	seedGoBenchKeys(b, 2)
	defer cleanupGoBench(2)

	k := 1
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		SetGlobal("ZBENCHGO", benchPayload, 2, IntSub(k))
		k += benchStride
		if k > benchKeySpace {
			k -= benchKeySpace
		}
	}
	b.StopTimer()
	secs := b.Elapsed().Seconds()
	if secs > 0 {
		b.ReportMetric(float64(b.N)/secs, "GREFS/s")
	}
}

func BenchmarkGoGREFS_MixRW(b *testing.B) {
	if !IsDBConnected() {
		b.Skip("YottaDB not connected")
	}
	seedGoBenchKeys(b, 3)
	defer cleanupGoBench(3)

	k := 1
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sub := IntSub(k)
		SetGlobal("ZBENCHGO", benchPayload, 3, sub)
		_ = GetGlobal("ZBENCHGO", 3, sub)
		k += benchStride
		if k > benchKeySpace {
			k -= benchKeySpace
		}
	}
	b.StopTimer()
	secs := b.Elapsed().Seconds()
	if secs > 0 {
		b.ReportMetric(float64(b.N*2)/secs, "GREFS/s")
	}
}

func BenchmarkGoGREFS_MixRW_Parallel(b *testing.B) {
	if !IsDBConnected() {
		b.Skip("YottaDB not connected")
	}
	var workerSeq atomic.Int64
	for w := 1; w <= 8; w++ {
		seedGoBenchKeys(b, 100+w)
	}
	defer func() {
		for w := 1; w <= 8; w++ {
			cleanupGoBench(100 + w)
		}
	}()

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		wid := 100 + int((workerSeq.Add(1)-1)%8) + 1
		k := 1
		for pb.Next() {
			sub := IntSub(k)
			SetGlobal("ZBENCHGO", benchPayload, wid, sub)
			_ = GetGlobal("ZBENCHGO", wid, sub)
			k += benchStride
			if k > benchKeySpace {
				k -= benchKeySpace
			}
		}
	})
	b.StopTimer()
	secs := b.Elapsed().Seconds()
	if secs > 0 {
		b.ReportMetric(float64(b.N*2)/secs, "GREFS/s")
	}
}

func BenchmarkGoGREFS_Session_MixRW(b *testing.B) {
	if !IsDBConnected() {
		b.Skip("YottaDB not connected")
	}
	seedGoBenchKeys(b, 4)
	defer cleanupGoBench(4)

	s := OpenSession()
	defer s.Close()
	part := s.Child("ZBENCHGO", 4)
	k := 1
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		n := s.IndexInt(part, k)
		s.SetStr(n, benchPayload)
		_ = n.Get()
		k += benchStride
		if k > benchKeySpace {
			k -= benchKeySpace
		}
	}
	b.StopTimer()
	secs := b.Elapsed().Seconds()
	if secs > 0 {
		b.ReportMetric(float64(b.N*2)/secs, "GREFS/s")
	}
}

func BenchmarkGoGREFS_Session_MixRW_Parallel(b *testing.B) {
	if !IsDBConnected() {
		b.Skip("YottaDB not connected")
	}
	var workerSeq atomic.Int64
	for w := 1; w <= 8; w++ {
		seedGoBenchKeys(b, 100+w)
	}
	defer func() {
		for w := 1; w <= 8; w++ {
			cleanupGoBench(100 + w)
		}
	}()

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		s := OpenSession()
		defer s.Close()
		wid := 100 + int((workerSeq.Add(1)-1)%8) + 1
		part := s.Child("ZBENCHGO", wid)
		k := 1
		for pb.Next() {
			n := s.IndexInt(part, k)
			s.SetStr(n, benchPayload)
			_ = n.Get()
			k += benchStride
			if k > benchKeySpace {
				k -= benchKeySpace
			}
		}
	})
	b.StopTimer()
	secs := b.Elapsed().Seconds()
	if secs > 0 {
		b.ReportMetric(float64(b.N*2)/secs, "GREFS/s")
	}
}

func BenchmarkGoGREFS_CallIn_Batch1000(b *testing.B) {
	if !IsDBConnected() {
		b.Skip("YottaDB not connected")
	}
	const pairs = 500 // 500 Sets + 500 Gets = 1000 GREFs per Call-In
	if _, err := CallM("BenchBatchRWFast", 10, 90, benchKeySpace); err != nil {
		b.Fatalf("BenchBatchRWFast warmup failed: %v", err)
	}
	defer KillGlobal("ZBENCH", 90)

	s := OpenSession()
	defer s.Close()
	fn, err := s.WrapRetInt("BenchBatchRWFast")
	if err != nil {
		b.Fatalf("WrapRetInt failed: %v", err)
	}

	callArgs := []any{pairs, 90, benchKeySpace}
	var totalGREFs int64
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		totalGREFs += int64(fn(callArgs...))
	}
	b.StopTimer()
	secs := b.Elapsed().Seconds()
	if secs > 0 {
		b.ReportMetric(float64(totalGREFs)/secs, "GREFS/s")
	}
	if totalGREFs != int64(b.N)*pairs*2 {
		b.Fatalf("GREFS verification mismatch: got %d, want %d", totalGREFs, int64(b.N)*pairs*2)
	}
}

func BenchmarkGoGREFS_CallIn_Batch1000_Parallel(b *testing.B) {
	if !IsDBConnected() {
		b.Skip("YottaDB not connected")
	}
	const pairs = 500 // 1000 GREFs per Call-In
	for w := 0; w < 8; w++ {
		if _, err := CallM("BenchBatchRWFast", 10, 90+w, benchKeySpace); err != nil {
			b.Fatalf("warmup wid %d failed: %v", 90+w, err)
		}
	}
	defer func() {
		for w := 1; w <= 8; w++ {
			KillGlobal(fmt.Sprintf("ZB%d", w))
		}
	}()

	var workerSeq atomic.Int64
	var totalGREFs atomic.Int64
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		s := OpenSession()
		defer s.Close()
		fn, err := s.WrapRetInt("BenchBatchRWFast")
		if err != nil {
			b.Errorf("WrapRetInt failed: %v", err)
			return
		}
		wid := 90 + int((workerSeq.Add(1)-1)%8)
		callArgs := []any{pairs, wid, benchKeySpace}
		var local int64
		for pb.Next() {
			local += int64(fn(callArgs...))
		}
		totalGREFs.Add(local)
	})
	b.StopTimer()
	secs := b.Elapsed().Seconds()
	if secs > 0 {
		b.ReportMetric(float64(totalGREFs.Load())/secs, "GREFS/s")
	}
}

func seedZB1Sub(wid int) {
	gbl := fmt.Sprintf("ZB%d", wid)
	fc := NewFastCursor1(gbl, benchPayload)
	if fc == nil {
		return
	}
	defer fc.Close()
	fc.BatchSet(benchKeySpace, 1, 1, benchKeySpace)
}

func BenchmarkGoGREFS_LeafTable_MixRW(b *testing.B) {
	if !IsDBConnected() {
		b.Skip("YottaDB not connected")
	}
	seedZB1Sub(1)
	defer KillGlobal("ZB1")

	s := OpenSession()
	defer s.Close()
	root := s.Root("ZB1")
	var leaves [benchKeySpace + 1]*yottadb.Node
	for i := 1; i <= benchKeySpace; i++ {
		leaves[i] = root.Child(IntSub(i))
	}

	k := 1
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		n := leaves[k]
		s.SetStr(n, benchPayload)
		_ = n.Get()
		k += benchStride
		if k > benchKeySpace {
			k -= benchKeySpace
		}
	}
	b.StopTimer()
	secs := b.Elapsed().Seconds()
	if secs > 0 {
		b.ReportMetric(float64(b.N*2)/secs, "GREFS/s")
	}
}

func BenchmarkGoGREFS_DirectCGo_Get(b *testing.B) {
	if !IsDBConnected() {
		b.Skip("YottaDB not connected")
	}
	seedZB1Sub(1)
	defer KillGlobal("ZB1")

	fc := NewFastCursor1("ZB1", benchPayload)
	defer fc.Close()

	k := 1
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = fc.GetInt(k)
		k += benchStride
		if k > benchKeySpace {
			k -= benchKeySpace
		}
	}
	b.StopTimer()
	secs := b.Elapsed().Seconds()
	if secs > 0 {
		b.ReportMetric(float64(b.N)/secs, "GREFS/s")
	}
}

func BenchmarkGoGREFS_DirectCGo_Set(b *testing.B) {
	if !IsDBConnected() {
		b.Skip("YottaDB not connected")
	}
	seedZB1Sub(2)
	defer KillGlobal("ZB2")

	fc := NewFastCursor1("ZB2", benchPayload)
	defer fc.Close()

	k := 1
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = fc.SetInt(k)
		k += benchStride
		if k > benchKeySpace {
			k -= benchKeySpace
		}
	}
	b.StopTimer()
	secs := b.Elapsed().Seconds()
	if secs > 0 {
		b.ReportMetric(float64(b.N)/secs, "GREFS/s")
	}
}

func BenchmarkGoGREFS_DirectCGo_MixRW(b *testing.B) {
	if !IsDBConnected() {
		b.Skip("YottaDB not connected")
	}
	seedZB1Sub(3)
	defer KillGlobal("ZB3")

	fc := NewFastCursor1("ZB3", benchPayload)
	defer fc.Close()

	k := 1
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = fc.MixRWInt(k)
		k += benchStride
		if k > benchKeySpace {
			k -= benchKeySpace
		}
	}
	b.StopTimer()
	secs := b.Elapsed().Seconds()
	if secs > 0 {
		b.ReportMetric(float64(b.N*2)/secs, "GREFS/s")
	}
}

func BenchmarkGoGREFS_DirectCGo_Batch1000(b *testing.B) {
	if !IsDBConnected() {
		b.Skip("YottaDB not connected")
	}
	seedZB1Sub(4)
	defer KillGlobal("ZB4")

	fc := NewFastCursor1("ZB4", benchPayload)
	defer fc.Close()

	const pairs = 500 // 1000 GREFs per CGo crossing
	k := 1
	var totalGREFs int64
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var g int
		k, g = fc.BatchMixRW(pairs, k, benchStride, benchKeySpace)
		totalGREFs += int64(g)
	}
	b.StopTimer()
	secs := b.Elapsed().Seconds()
	if secs > 0 {
		b.ReportMetric(float64(totalGREFs)/secs, "GREFS/s")
	}
}

func BenchmarkGoGREFS_DirectCGo_Batch1000_Seq(b *testing.B) {
	if !IsDBConnected() {
		b.Skip("YottaDB not connected")
	}
	seedZB1Sub(5)
	defer KillGlobal("ZB5")

	fc := NewFastCursor1("ZB5", benchPayload)
	defer fc.Close()

	const pairs = 500 // 1000 GREFs per CGo crossing
	k := 1
	var totalGREFs int64
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var g int
		k, g = fc.BatchMixRW(pairs, k, 1, benchKeySpace)
		totalGREFs += int64(g)
	}
	b.StopTimer()
	secs := b.Elapsed().Seconds()
	if secs > 0 {
		b.ReportMetric(float64(totalGREFs)/secs, "GREFS/s")
	}
}

func TestFastCursorCorrectness(t *testing.T) {
	if !IsDBConnected() {
		t.Skip("YottaDB not connected")
	}
	defer KillGlobal("ZB8")
	defer KillGlobal("ZBENCHGO", 88)

	fc1 := NewFastCursor1("ZB8", benchPayload)
	if fc1 == nil {
		t.Fatal("NewFastCursor1 returned nil")
	}
	defer fc1.Close()

	if st := fc1.SetInt(42); st != 0 {
		t.Fatalf("SetInt(42) failed with status %d", st)
	}
	if n := fc1.GetInt(42); n != len(benchPayload) {
		t.Fatalf("GetInt(42) returned len %d, want %d", n, len(benchPayload))
	}
	if got := string(fc1.ValueBytes()); got != benchPayload {
		t.Fatalf("ValueBytes() = %q, want %q", got, benchPayload)
	}

	nextK, grefs := fc1.BatchMixRW(50, 1, 7, 100)
	if grefs != 100 {
		t.Fatalf("BatchMixRW(50) grefs = %d, want 100", grefs)
	}
	if nextK < 1 || nextK > 100 {
		t.Fatalf("BatchMixRW nextK = %d out of range", nextK)
	}

	fc2 := NewFastCursor2("ZBENCHGO", 88, "hello-fast-2sub")
	if fc2 == nil {
		t.Fatal("NewFastCursor2 returned nil")
	}
	defer fc2.Close()
	if n := fc2.MixRWInt(7); n != len("hello-fast-2sub") {
		t.Fatalf("MixRWInt(7) len = %d, want %d", n, len("hello-fast-2sub"))
	}
	if got := GetGlobal("ZBENCHGO", 88, 7); got != "hello-fast-2sub" {
		t.Fatalf("GetGlobal(ZBENCHGO, 88, 7) = %q, want %q", got, "hello-fast-2sub")
	}
}

// TestGoGREFSMultiProcWorker is a multi-process Go worker entry point invoked
// by scripts/bench-grefs.sh (via compiled `go test -c` binary) when YDB_GO_WORKER=1.
// Each OS process gets its own libyottadb.so instance pinned to REG<WID>, bypassing
// libyottadb's intra-process engine lock for linear multi-core Go GREFS/s scaling.
func TestGoGREFSMultiProcWorker(t *testing.T) {
	if os.Getenv("YDB_GO_WORKER") != "1" {
		t.Skip("set YDB_GO_WORKER=1 to run multi-process Go GREFS worker")
	}
	if !IsDBConnected() {
		t.Fatal("YottaDB not connected")
	}

	mode := os.Getenv("YDB_GO_MODE")
	if mode == "" {
		mode = "direct_batch_rw"
	}
	wid, _ := strconv.Atoi(os.Getenv("YDB_GO_WID"))
	if wid <= 0 {
		wid = 1
	}
	keys, _ := strconv.Atoi(os.Getenv("YDB_GO_KEYS"))
	if keys <= 0 {
		keys = benchKeySpace
	}
	durSec, _ := strconv.Atoi(os.Getenv("YDB_GO_DUR"))
	if durSec <= 0 {
		durSec = 2
	}
	startUT, _ := strconv.ParseInt(os.Getenv("YDB_GO_STARTUT"), 10, 64)

	shard := ((wid - 1) % 8) + 1
	gbl := fmt.Sprintf("ZB%d", shard)

	// Ensure shard is seeded
	fc := NewFastCursor1(gbl, benchPayload)
	if fc == nil {
		t.Fatal("NewFastCursor1 returned nil")
	}
	defer fc.Close()
	if fc.GetInt(1) <= 0 {
		fc.BatchSet(keys, 1, 1, keys)
	}

	var s *YDBSession
	var leaves []*yottadb.Node
	var callInFn func(args ...any) int
	if mode == "leaftable_mix_rw" {
		s = OpenSession()
		defer s.Close()
		root := s.Root(gbl)
		leaves = make([]*yottadb.Node, keys+1)
		for i := 1; i <= keys; i++ {
			leaves[i] = root.Child(IntSub(i))
		}
	} else if mode == "callin_batch_rw" {
		s = OpenSession()
		defer s.Close()
		var err error
		callInFn, err = s.WrapRetInt("BenchBatchRWFast")
		if err != nil {
			t.Fatalf("WrapRetInt failed: %v", err)
		}
		_ = callInFn(10, shard, keys)
	}

	// Barrier sync matching MUMPS workers
	if startUT > 0 {
		for time.Now().UnixMicro() < startUT {
		}
	}

	t0 := time.Now().UnixMicro()
	endUT := t0 + int64(durSec)*1_000_000
	var grefs int64
	k := 1
	stride := benchStride
	if keys < 100 || keys%stride == 0 {
		stride = 1
	}

	switch mode {
	case "direct_mix_rw":
		for time.Now().UnixMicro() < endUT {
			for i := 0; i < 250; i++ {
				_ = fc.MixRWInt(k)
				k += stride
				if k > keys {
					k -= keys
				}
			}
			grefs += 500
		}
	case "direct_batch_rw":
		for time.Now().UnixMicro() < endUT {
			var g int
			k, g = fc.BatchMixRW(500, k, stride, keys)
			grefs += int64(g)
		}
	case "direct_batch_rw_seq":
		for time.Now().UnixMicro() < endUT {
			var g int
			k, g = fc.BatchMixRW(500, k, 1, keys)
			grefs += int64(g)
		}
	case "leaftable_mix_rw":
		for time.Now().UnixMicro() < endUT {
			for i := 0; i < 250; i++ {
				n := leaves[k]
				s.SetStr(n, benchPayload)
				_ = n.Get()
				k += stride
				if k > keys {
					k -= keys
				}
			}
			grefs += 500
		}
	case "callin_batch_rw":
		callArgs := []any{500, shard, keys}
		for time.Now().UnixMicro() < endUT {
			grefs += int64(callInFn(callArgs...))
		}
	default:
		t.Fatalf("unknown YDB_GO_MODE: %s", mode)
	}

	t1 := time.Now().UnixMicro()
	fmt.Printf("GO_WORKER|mode=%s|wid=%d|pid=%d|t0=%d|t1=%d|grefs=%d\n", mode, wid, os.Getpid(), t0, t1, grefs)
}
